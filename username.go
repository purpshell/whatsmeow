// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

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
