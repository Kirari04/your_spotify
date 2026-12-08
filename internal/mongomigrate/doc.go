// Package mongomigrate streams a stable legacy YourSpotify MongoDB database
// into a destination supplied by the caller.
//
// NewMongoSource discovers the legacy edition from the migrations marker and
// collections. Hanuta f75b0d3 and 1.20.2 have the same database schema. A
// dump without a marker can use the shared schema. Decode supports the row
// layouts of both editions. The source preserves catalog links and playback
// facts exactly as stored, including repeated plays and incomplete metadata.
// The sink can resolve forward references after ingesting all catalog rows.
//
// Run replays ordered MongoDB ObjectIDs on restart. The sink owns atomic
// writes, upserts by MongoDB identity, and a durable marker bound to the
// source and contract version. Use a stable source copy for the entire run
// and any replays. Stop the old app and other writers before taking the
// backup. Restore onto an isolated MongoDB instance started with
// --setParameter ttlMonitorEnabled=false, or restore without TTL indexes
// (mongorestore --noIndexRestore omits all restored secondary indexes).
// Stopping the app alone leaves MongoDB's TTL monitor running. Hanuta's
// spotifyusages and spotifylimitevents can lose documents after 91 days.
// The runner only reads the source. It checks collection identities
// and exact counts before streaming and before completion, and checks
// streamed counts against the initial ones. Equal counts cannot detect
// in-place updates or changes that cancel out, so keep the copy frozen.
// Destination validation also checks per-owner playback totals, date extrema
// and a digest of listen identities, playback facts and visibility reasons.
//
// Import jobs retain the original status, next input offset and upload paths
// in file order. The uploads were on the legacy server filesystem. Use
// UploadName with an explicitly supplied copy of that filesystem's
// /tmp/imports/ directory when staging files for the destination. Legacy
// offsets count input records in the ordered concatenation of the files.
// Resume from the saved offset only with a compatible parser and duplicate
// check. When replaying from the beginning with a different parser, keep the
// original checkpoint and deduplicate through the new importer's normal
// duplicate check. Hanuta resumes "progress" and "waiting" jobs on startup
// and leaves "paused" jobs for the user. Upstream had no startup resume.
// ISRC lookup and merge jobs retain their wait and apply state for the
// destination worker to interpret. Both jobs' slowdownMs fields represent
// optional, possibly fractional milliseconds. Preserve them through BSON
// decoding and apply any required rounding only in the destination mapping.
//
// Upstream's users.tracks array was a redundant reverse index over infos.
// Application session keys and Mongo migration history do not enter the
// destination. The migration handles Spotify account grants so users can
// open new browser sessions after cutover.
package mongomigrate
