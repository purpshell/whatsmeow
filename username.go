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
	"regexp"
	"strings"

	"github.com/google/uuid"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

const (
	queryGetOwnUsername    = "25347099718279209"
	queryCheckUsername     = "26122779627399568"
	mutationSetUsername    = "25757341163897635"
	mutationSetUsernamePIN = "9749436995157074"
)

var usernameErrorCodes = map[int]error{
	40601: ErrUsernameNotAvailable,
	40602: ErrUsernameSetOverLimit,
	40603: ErrUsernameChangeBlocked,
	42901: ErrUsernameKeyRequestorRateLimited,
	42902: ErrUsernameKeyRequesteeRateLimited,
}

// usernameKeyRegex is the default value of WhatsApp's username_key_regex config.
var usernameKeyRegex = regexp.MustCompile(`^([0-9]{4}|[A-Z0-9]{6})$`)

const usernameMexSuccess = "SUCCESS"

func (cli *Client) sendUsernameMexIQ(ctx context.Context, queryID string, variables map[string]any) (json.RawMessage, error) {
	data, err := cli.sendMexIQ(ctx, queryID, variables)
	var gqlErr types.GraphQLError
	if errors.As(err, &gqlErr) {
		if known, ok := usernameErrorCodes[gqlErr.Extensions.ErrorCode]; ok {
			err = fmt.Errorf("%w: %w", known, err)
		}
	}
	return data, err
}

// NewUsernameSessionID returns a session ID for CheckUsernameAvailability and SetUsername.
// WhatsApp clients use one session ID for all the checks and the final set of one username change.
func NewUsernameSessionID() string {
	return uuid.NewString()
}

type respGetOwnUsername struct {
	Get *struct {
		Info *types.OwnUsernameInfo `json:"username_info"`
	} `json:"xwa2_username_get"`
}

// GetOwnUsername gets the current user's username, username state and username key (PIN).
//
// If the user doesn't have a username, the returned struct is empty.
func (cli *Client) GetOwnUsername(ctx context.Context) (*types.OwnUsernameInfo, error) {
	data, err := cli.sendUsernameMexIQ(ctx, queryGetOwnUsername, map[string]any{})
	var gqlErr types.GraphQLError
	if errors.Is(err, ErrIQNotFound) || (errors.As(err, &gqlErr) && gqlErr.Extensions.ErrorCode == 404) {
		return &types.OwnUsernameInfo{}, nil
	} else if err != nil {
		return nil, err
	}
	var resp respGetOwnUsername
	if err = json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse username response: %w", err)
	} else if resp.Get == nil || resp.Get.Info == nil {
		return &types.OwnUsernameInfo{}, nil
	}
	return resp.Get.Info, nil
}

type respCheckUsername struct {
	Check *struct {
		Result      string   `json:"result"`
		Suggestions []string `json:"suggestions"`
	} `json:"xwa2_username_check"`
}

// CheckUsernameAvailability checks whether the current user can claim the given username.
// If not, the server may suggest similar usernames.
//
// The session ID should come from NewUsernameSessionID and be passed to SetUsername too.
// If it's empty, a new one is generated.
func (cli *Client) CheckUsernameAvailability(ctx context.Context, username, sessionID string) (*types.UsernameAvailability, error) {
	if sessionID == "" {
		sessionID = NewUsernameSessionID()
	}
	data, err := cli.sendUsernameMexIQ(ctx, queryCheckUsername, map[string]any{
		"input":      username,
		"session_id": sessionID,
		"source":     "USER_INPUT",
	})
	if err != nil {
		return nil, err
	}
	var resp respCheckUsername
	if err = json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse username check response: %w", err)
	} else if resp.Check == nil {
		return nil, &ElementMissingError{Tag: "xwa2_username_check", In: "username check response"}
	}
	return &types.UsernameAvailability{
		Available:   resp.Check.Result == usernameMexSuccess,
		Suggestions: resp.Check.Suggestions,
	}, nil
}

func checkUsernameMexResult(data json.RawMessage, field string) error {
	var resp map[string]*struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("failed to parse %s response: %w", field, err)
	} else if resp[field] == nil {
		return &ElementMissingError{Tag: field, In: "username response"}
	} else if resp[field].Result != usernameMexSuccess {
		return fmt.Errorf("%s returned %q", field, resp[field].Result)
	}
	return nil
}

// SetUsername sets the current user's username. An empty username removes it.
//
// The session ID should be the one used for CheckUsernameAvailability. If it's empty, a new one is generated.
// If the account has a reserved username, SetUsername claims it as reserved, like WhatsApp clients do.
func (cli *Client) SetUsername(ctx context.Context, username, sessionID string) error {
	variables := map[string]any{}
	if username != "" {
		current, err := cli.GetOwnUsername(ctx)
		if err != nil {
			return fmt.Errorf("failed to get current username state: %w", err)
		}
		if sessionID == "" {
			sessionID = NewUsernameSessionID()
		}
		variables = map[string]any{
			"input":      username,
			"reserved":   current.State == types.UsernameStateReserved,
			"session_id": sessionID,
			"source":     "USER_INPUT",
		}
	}
	data, err := cli.sendUsernameMexIQ(ctx, mutationSetUsername, variables)
	if err != nil {
		return err
	} else if err = checkUsernameMexResult(data, "xwa2_username_set"); err != nil {
		return err
	}
	if ownLID := cli.getOwnLID(); !ownLID.IsEmpty() {
		cli.storeContactUsernames(ctx, []store.ContactUsernameEntry{{JID: ownLID.ToNonAD(), Username: username}})
	}
	return nil
}

// SetUsernamePIN sets the username key (PIN) that others need to find the current user by username.
// An empty PIN removes it.
func (cli *Client) SetUsernamePIN(ctx context.Context, pin string) error {
	variables := map[string]any{}
	if pin != "" {
		if !usernameKeyRegex.MatchString(pin) {
			return fmt.Errorf("username key must be 4 digits or 6 uppercase letters and digits")
		}
		variables["pin"] = pin
	}
	data, err := cli.sendUsernameMexIQ(ctx, mutationSetUsernamePIN, variables)
	if err != nil {
		return err
	}
	return checkUsernameMexResult(data, "xwa2_username_pin_set")
}

func (cli *Client) storeContactUsernames(ctx context.Context, entries []store.ContactUsernameEntry) {
	if len(entries) == 0 {
		return
	}
	err := cli.Store.Contacts.PutManyContactUsernames(ctx, entries)
	if err != nil {
		cli.Log.Warnf("Failed to store usernames: %v", err)
	}
}

// appendUsernameForLID adds the username for the first LID in jids. Usernames are only stored for LIDs.
func appendUsernameForLID(entries []store.ContactUsernameEntry, username string, jids ...types.JID) []store.ContactUsernameEntry {
	if username == "" {
		return entries
	}
	for _, jid := range jids {
		if jid.Server == types.HiddenUserServer {
			return append(entries, store.ContactUsernameEntry{JID: jid.ToNonAD(), Username: username})
		}
	}
	return entries
}

func messageSourceUsernames(source *types.MessageSource) []store.ContactUsernameEntry {
	var entries []store.ContactUsernameEntry
	entries = appendUsernameForLID(entries, source.SenderUsername, source.Sender, source.SenderAlt)
	if !source.IsGroup {
		entries = appendUsernameForLID(entries, source.RecipientUsername, source.Chat, source.RecipientAlt)
	}
	for _, recipient := range source.BroadcastRecipients {
		entries = appendUsernameForLID(entries, recipient.Username, recipient.LID)
	}
	return entries
}

func (cli *Client) storeBlocklistUsernames(ctx context.Context, blocklist *types.Blocklist) {
	var entries []store.ContactUsernameEntry
	for _, item := range blocklist.Items {
		entries = appendUsernameForLID(entries, item.Username, item.LID)
	}
	cli.storeContactUsernames(ctx, entries)
}

// usyncContactError returns the error the server put in the <result><contact> node of a usync response, if any.
// Username lookups that try too many keys fail this way with codes 42901 and 42902.
func usyncContactError(usync *waBinary.Node) error {
	errNode, ok := usync.GetOptionalChildByTag("result", "contact", "error")
	if !ok {
		return nil
	}
	ag := errNode.AttrGetter()
	iqErr := &IQError{Code: ag.OptionalInt("code"), Text: ag.OptionalString("text")}
	if known, ok := usernameErrorCodes[iqErr.Code]; ok {
		return fmt.Errorf("%w: %w", known, iqErr)
	}
	return fmt.Errorf("usync contact query failed: %w", iqErr)
}

func parseUsernameResolution(list *waBinary.Node) (types.UsernameResolution, error) {
	children := list.GetChildren()
	if len(children) != 1 || children[0].Tag != "user" {
		return types.UsernameResolution{}, ErrUsernameNotFound
	}
	user := children[0]
	contact := user.GetChildByTag("contact")
	contactAttrs := contact.AttrGetter()
	if contactAttrs.OptionalString("type") == "out" {
		return types.UsernameResolution{}, ErrUsernameNotFound
	}
	lid := user.AttrGetter().OptionalJIDOrEmpty("jid").ToNonAD()
	if lid.IsEmpty() {
		return types.UsernameResolution{KeyRequired: true}, nil
	} else if lid.Server != types.HiddenUserServer {
		return types.UsernameResolution{}, fmt.Errorf("username resolved to non-LID JID %s", lid)
	}
	return types.UsernameResolution{
		LID:      lid,
		Username: contactAttrs.OptionalString("username"),
	}, nil
}

// ResolveUsername finds the LID of the user with the given username. A leading @ is ignored.
//
// If the user has a username key, it must be given. Otherwise, the result has KeyRequired set.
// Keys are 4 digits or 6 uppercase letters and digits.
func (cli *Client) ResolveUsername(ctx context.Context, username, key string) (types.UsernameResolution, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if len(username) < 3 || len(username) > 35 {
		return types.UsernameResolution{}, fmt.Errorf("username must contain 3 to 35 characters")
	} else if key != "" && !usernameKeyRegex.MatchString(key) {
		return types.UsernameResolution{}, fmt.Errorf("username key must be 4 digits or 6 uppercase letters and digits")
	}
	resp, err := cli.usyncResponse(ctx, []types.JID{types.EmptyJID}, "query", "interactive", []waBinary.Node{
		{Tag: "contact", Attrs: waBinary.Attrs{"addressing_mode": "lid"}},
		{Tag: "business", Content: []waBinary.Node{{Tag: "verified_name"}}},
	}, UsyncQueryExtras{Username: username, UsernameKey: key})
	if err != nil {
		return types.UsernameResolution{}, err
	} else if err = usyncContactError(resp); err != nil {
		return types.UsernameResolution{}, err
	}
	list, ok := resp.GetOptionalChildByTag("list")
	if !ok {
		return types.UsernameResolution{}, &ElementMissingError{Tag: "list", In: "response to usync query"}
	}
	result, err := parseUsernameResolution(&list)
	if err != nil || result.KeyRequired {
		return result, err
	}
	if result.Username == "" {
		result.Username = username
	}
	cli.storeContactUsernames(ctx, []store.ContactUsernameEntry{{JID: result.LID, Username: result.Username}})
	return result, nil
}
