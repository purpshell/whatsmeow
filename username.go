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
