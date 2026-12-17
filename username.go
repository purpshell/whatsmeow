// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

const (
	queryGetOwnUsername    = "25347099718279209"
	queryCheckUsername     = "26122779627399568"
	mutationSetUsername    = "25757341163897635"
	mutationSetUsernamePIN = "9749436995157074"
)

// Error codes that SetUsername may return in [types.GraphQLErrorExtensions.ErrorCode].
const (
	UsernameErrorNotAvailable  = 40601
	UsernameErrorSetOverLimit  = 40602
	UsernameErrorChangeBlocked = 40603
)

// Error codes that ResolveUsername may return in [UsyncError.Code] when trying too many PINs.
const (
	UsernameErrorPINRequesterRateLimited = 42901
	UsernameErrorPINRequesteeRateLimited = 42902
)

const mexResultSuccess = "SUCCESS"

type respGetOwnUsername struct {
	Data *struct {
		Info *types.OwnUsernameInfo `json:"username_info"`
	} `json:"xwa2_username_get"`
}

// GetOwnUsername gets the username, username state and username PIN of the current user.
//
// If the user doesn't have a username, the returned struct will be empty.
func (cli *Client) GetOwnUsername(ctx context.Context) (*types.OwnUsernameInfo, error) {
	resp, err := cli.sendMexIQ(ctx, queryGetOwnUsername, map[string]any{})
	var gqlErr types.GraphQLError
	if errors.Is(err, ErrIQNotFound) || (errors.As(err, &gqlErr) && gqlErr.Extensions.ErrorCode == 404) {
		return &types.OwnUsernameInfo{}, nil
	} else if err != nil {
		return nil, err
	}
	var respData respGetOwnUsername
	err = json.Unmarshal(resp, &respData)
	if err != nil {
		return nil, err
	} else if respData.Data == nil || respData.Data.Info == nil {
		return &types.OwnUsernameInfo{}, nil
	}
	return respData.Data.Info, nil
}

type respCheckUsername struct {
	Data *struct {
		Result      string   `json:"result"`
		Suggestions []string `json:"suggestions"`
	} `json:"xwa2_username_check"`
}

// CheckUsernameAvailability checks whether the given username can be claimed by the current user.
// If it can't, the server may suggest similar usernames that are available.
func (cli *Client) CheckUsernameAvailability(ctx context.Context, username string) (*types.UsernameAvailability, error) {
	resp, err := cli.sendMexIQ(ctx, queryCheckUsername, map[string]any{
		"input":      username,
		"session_id": uuid.NewString(),
		"source":     "USER_INPUT",
	})
	if err != nil {
		return nil, err
	}
	var respData respCheckUsername
	err = json.Unmarshal(resp, &respData)
	if err != nil {
		return nil, err
	} else if respData.Data == nil {
		return nil, fmt.Errorf("missing xwa2_username_check in response")
	}
	return &types.UsernameAvailability{
		Available:   respData.Data.Result == mexResultSuccess,
		Suggestions: respData.Data.Suggestions,
	}, nil
}

type respMexResult struct {
	Result string `json:"result"`
}

func checkMexResult(resp json.RawMessage, field string) error {
	var respData map[string]*respMexResult
	err := json.Unmarshal(resp, &respData)
	if err != nil {
		return err
	} else if respData[field] == nil {
		return fmt.Errorf("missing %s in response", field)
	} else if respData[field].Result != mexResultSuccess {
		return fmt.Errorf("unexpected %s result %q", field, respData[field].Result)
	}
	return nil
}

// SetUsername sets the username of the current user. An empty username removes the current username.
//
// If the account has a username reserved for it (i.e. [types.OwnUsernameInfo.State] is [types.UsernameStateReserved]),
// reserved should be set to true.
func (cli *Client) SetUsername(ctx context.Context, username string, reserved bool) error {
	variables := map[string]any{}
	if username != "" {
		variables = map[string]any{
			"input":      username,
			"reserved":   reserved,
			"session_id": uuid.NewString(),
			"source":     "USER_INPUT",
		}
	}
	resp, err := cli.sendMexIQ(ctx, mutationSetUsername, variables)
	if err != nil {
		return err
	}
	return checkMexResult(resp, "xwa2_username_set")
}

// SetUsernamePIN sets the PIN (also called username key) that other users must know to start a chat
// with the current user by username. An empty PIN removes the current PIN.
func (cli *Client) SetUsernamePIN(ctx context.Context, pin string) error {
	variables := map[string]any{}
	if pin != "" {
		variables["pin"] = pin
	}
	resp, err := cli.sendMexIQ(ctx, mutationSetUsernamePIN, variables)
	if err != nil {
		return err
	}
	return checkMexResult(resp, "xwa2_username_pin_set")
}

// ResolveUsername finds the user who has the given username. The username must not include the @ prefix.
//
// If the user has set a username PIN, it must be provided, otherwise ErrUsernamePINRequired is returned.
func (cli *Client) ResolveUsername(ctx context.Context, username, pin string) (*types.ResolvedUsername, error) {
	contactAttrs := waBinary.Attrs{"username": username}
	if pin != "" {
		contactAttrs["pin"] = pin
	}
	resp, err := cli.sendUsync(ctx, "query", "interactive", []waBinary.Node{
		{Tag: "contact", Attrs: waBinary.Attrs{"addressing_mode": "lid"}},
		{Tag: "business", Content: []waBinary.Node{{Tag: "verified_name"}}},
	}, []waBinary.Node{{
		Tag:     "user",
		Content: []waBinary.Node{{Tag: "contact", Attrs: contactAttrs}},
	}})
	if err != nil {
		return nil, err
	}
	return cli.parseResolvedUsername(ctx, resp)
}

func (cli *Client) parseResolvedUsername(ctx context.Context, resp *waBinary.Node) (*types.ResolvedUsername, error) {
	if errNode, ok := resp.GetOptionalChildByTag("result", "contact", "error"); ok {
		ag := errNode.AttrGetter()
		return nil, &UsyncError{Protocol: "contact", Code: ag.Int("code"), Text: ag.OptionalString("text")}
	}
	list := resp.GetChildByTag("list")
	users := list.GetChildrenByTag("user")
	if len(users) != 1 {
		return nil, ErrUsernameNotFound
	}
	contactNode := users[0].GetChildByTag("contact")
	if errNode, ok := contactNode.GetOptionalChildByTag("error"); ok {
		ag := errNode.AttrGetter()
		return nil, &UsyncError{Protocol: "contact", Code: ag.Int("code"), Text: ag.OptionalString("text")}
	}
	cag := contactNode.AttrGetter()
	if cag.OptionalString("type") == "out" {
		return nil, ErrUsernameNotFound
	}
	jid := users[0].AttrGetter().OptionalJIDOrEmpty("jid")
	if jid.IsEmpty() {
		return nil, ErrUsernamePINRequired
	}
	info := &types.ResolvedUsername{
		JID:      jid.ToNonAD(),
		Username: cag.OptionalString("username"),
	}
	businessNode, ok := users[0].GetOptionalChildByTag("business")
	if ok {
		var err error
		info.PhoneNumber = businessNode.AttrGetter().OptionalJIDOrEmpty("pn_jid").ToNonAD()
		info.VerifiedName, err = parseVerifiedName(businessNode)
		if err != nil {
			cli.Log.Warnf("Failed to parse %s's verified name details: %v", info.JID, err)
		}
	}
	if info.JID.Server == types.HiddenUserServer && info.PhoneNumber.Server == types.DefaultUserServer {
		err := cli.Store.LIDs.PutLIDMapping(ctx, info.JID, info.PhoneNumber)
		if err != nil {
			cli.Log.Warnf("Failed to store LID mapping for %s: %v", info.JID, err)
		}
	}
	return info, nil
}
