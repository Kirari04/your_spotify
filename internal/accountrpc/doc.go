// Package accountrpc implements the SQLite-backed AccountService.
//
// The server supplies a cookie-session authenticator and mounts the handler
// inside its RPC request boundary. All RPCs require a signed-in account.
// Share-token resolution is a separate read-side concern. Access to these
// methods cannot be obtained through a share token.
//
// Preference updates change only present fields. An empty timezone uses the
// instance timezone. The date format is "default" for browser formatting or a
// locale with a two- or three-letter language code and optional script and
// region, such as "zh-Hant-TW" or "es-419". GroupHistory maps to history_line.
// Existing timezone and locale values are preserved on edits to other fields.
// Share-token rotation replaces the old token immediately and revocation
// clears it. An empty response token indicates that sharing is disabled.
//
// Admin reads check the caller's role in the same SQLite snapshot. Admin writes
// check the caller, apply the last-admin rule where relevant, and mutate in one
// transaction. Target IDs are positive decimal SQLite account IDs. Admins may
// delete or demote themselves if another admin remains. The list returns only
// account IDs, display names, roles, and Spotify reauthorization flags.
//
// Deletion cascades through settings, credentials, sessions, listens and their
// artist credits, import jobs, and blacklist entries. Shared catalog entries
// remain available. Account IDs are allocated with AUTOINCREMENT so a request
// authenticated before deletion cannot act as a replacement account.
//
// Artist blacklist management, retained upload file cleanup, share-link guest
// routes, and waking running import workers after a budget change are outside
// the AccountService contract.
package accountrpc
