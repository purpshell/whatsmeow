# whatsmeow
[![Go Reference](https://pkg.go.dev/badge/go.mau.fi/whatsmeow.svg)](https://pkg.go.dev/go.mau.fi/whatsmeow)

whatsmeow is a Go library for the WhatsApp web multidevice API.

## Discussion
Matrix room: [#whatsmeow:maunium.net](https://matrix.to/#/#whatsmeow:maunium.net)

For questions about the WhatsApp protocol (like how to send a specific type of
message), you can also use the [WhatsApp protocol Q&A] section on GitHub
discussions.

[WhatsApp protocol Q&A]: https://github.com/tulir/whatsmeow/discussions/categories/whatsapp-protocol-q-a

## Usage
The [godoc](https://pkg.go.dev/go.mau.fi/whatsmeow) includes docs for all methods and event types.
There's also a [simple example](https://pkg.go.dev/go.mau.fi/whatsmeow#example-package) at the top.

## Features
Most core features are already present:

* Sending messages to private chats and groups (both text and media)
* Receiving all messages
* Managing groups and receiving group change events
* Joining via invite messages, using and creating invite links
* Sending and receiving typing notifications
* Sending and receiving delivery and read receipts
* Reading and writing app state (contact list, chat pin/mute status, etc)
* Sending and handling retry receipts if message decryption fails
* Sending status messages (experimental, may not work for large contact lists)

Things that are not yet implemented:

* Sending broadcast list messages (this is not supported on WhatsApp web either)
* Calls

### Business chat assignment

This requires a WhatsApp Business account with `smb_md_agent_chat_assignment_enabled`.
Use `Client.GetAgents`, `GetChatAgent` and `GetAssignedChats` after regular app
state sync. Pass the chat JID (LID when available) to `AssignChat` or
`UnassignChat`. Subscribe to `events.DeviceAgent` and `events.ChatAssignment`.
Unknown agents delay assignment events until synced. An empty agent ID means
unassigned. SQL stores persist this state. Custom app state stores can implement
`store.AssignmentStore` for persistence, otherwise state lasts for the client
lifetime. Existing sessions may need a one-time full regular sync to bootstrap
historical state. Opened status is separate and unsupported. Only the sync
format has been verified, not live server eligibility or acceptance.
