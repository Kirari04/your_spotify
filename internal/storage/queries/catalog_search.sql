-- name: SearchCatalogTracks :many
WITH search AS (SELECT lower(CAST(sqlc.arg(query) AS TEXT)) AS needle)
SELECT tracks.*
FROM tracks_name_search
CROSS JOIN tracks ON tracks.id = tracks_name_search.rowid
CROSS JOIN search
WHERE tracks_name_search.name MATCH sqlc.arg(phrase)
  AND tracks.merged_into IS NULL
  AND EXISTS (
    SELECT 1 FROM listens
    WHERE user_id = sqlc.arg(user_id) AND track_id = tracks.id
      AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
  )
ORDER BY CASE
    WHEN lower(tracks.name) = search.needle THEN 0
    WHEN instr(lower(tracks.name), search.needle) = 1 THEN 1
    WHEN instr(lower(tracks.name), ' ' || search.needle) > 0 THEN 2
    ELSE 3
  END, length(tracks.name), tracks.spotify_id
LIMIT 20;

-- name: SearchCatalogAlbums :many
WITH search AS (SELECT lower(CAST(sqlc.arg(query) AS TEXT)) AS needle)
SELECT albums.*
FROM albums_name_search
CROSS JOIN albums ON albums.id = albums_name_search.rowid
CROSS JOIN search
WHERE albums_name_search.name MATCH sqlc.arg(phrase)
  AND EXISTS (
    SELECT 1 FROM listens
    WHERE user_id = sqlc.arg(user_id) AND album_id = albums.id
      AND removed = FALSE AND artist_blacklisted = FALSE AND legacy_hidden = FALSE
  )
ORDER BY CASE
    WHEN lower(albums.name) = search.needle THEN 0
    WHEN instr(lower(albums.name), search.needle) = 1 THEN 1
    WHEN instr(lower(albums.name), ' ' || search.needle) > 0 THEN 2
    ELSE 3
  END, length(albums.name), albums.spotify_id
LIMIT 20;

-- name: SearchCatalogArtists :many
WITH search AS (SELECT lower(CAST(sqlc.arg(query) AS TEXT)) AS needle)
SELECT artists.*
FROM artists_name_search
CROSS JOIN artists ON artists.id = artists_name_search.rowid
CROSS JOIN search
WHERE artists_name_search.name MATCH sqlc.arg(phrase)
  AND EXISTS (
    SELECT 1 FROM listen_artists
    CROSS JOIN listens ON listens.id = listen_artists.listen_id
    WHERE listen_artists.artist_id = artists.id AND listens.user_id = sqlc.arg(user_id)
      AND listens.removed = FALSE AND listens.artist_blacklisted = FALSE AND listens.legacy_hidden = FALSE
  )
ORDER BY CASE
    WHEN lower(artists.name) = search.needle THEN 0
    WHEN instr(lower(artists.name), search.needle) = 1 THEN 1
    WHEN instr(lower(artists.name), ' ' || search.needle) > 0 THEN 2
    ELSE 3
  END, length(artists.name), artists.spotify_id
LIMIT 20;

-- name: ListBlacklistedArtists :many
SELECT artists.*
FROM user_blacklisted_artists
JOIN artists ON artists.id = user_blacklisted_artists.artist_id
WHERE user_blacklisted_artists.user_id = sqlc.arg(user_id)
ORDER BY artists.name COLLATE NOCASE, artists.spotify_id;

-- name: GetArtistForBlacklist :one
SELECT artists.id
FROM artists
WHERE artists.spotify_id = sqlc.arg(spotify_id)
  AND (
    EXISTS (
      SELECT 1 FROM user_blacklisted_artists
      WHERE user_blacklisted_artists.user_id = sqlc.arg(user_id) AND user_blacklisted_artists.artist_id = artists.id
    )
    OR EXISTS (
      SELECT 1 FROM listens
      WHERE listens.user_id = sqlc.arg(user_id) AND listens.primary_artist_id = artists.id AND listens.removed = FALSE
    )
    OR EXISTS (
      SELECT 1 FROM listen_artists
      CROSS JOIN listens ON listens.id = listen_artists.listen_id
      WHERE listen_artists.artist_id = artists.id AND listens.user_id = sqlc.arg(user_id)
        AND listens.removed = FALSE
    )
  );
