WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 10)
INSERT INTO users (id, spotify_id, display_name) SELECT i, 'u' || i, 'User ' || i FROM n;
INSERT INTO user_settings (user_id) SELECT id FROM users;
WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 500)
INSERT INTO artists (id, spotify_id, name) SELECT i, 'artist-' || i, 'Artist ' || i FROM n;
WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 500)
INSERT INTO albums (id, spotify_id, name, cover_url) SELECT i, 'album-' || i, 'Album ' || i, '' FROM n;
WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i < 4999)
INSERT INTO tracks (id, spotify_id, name, album_id, duration_ms)
SELECT i+1, 'track-' || (i+1), 'Song ' || (i+1), i / 10 + 1, 120000 FROM n;
WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i+1 < ?),
    plays AS (SELECT i, (i * 71 + i / 27) % 5000 AS song,
                    CASE WHEN i % 20 < 11 THEN 1 ELSE 2 + i % 9 END AS owner
              FROM n)
INSERT INTO listens (user_id, track_id, original_track_id, album_id, primary_artist_id, played_at_ms,
                     duration_ms, removed, artist_blacklisted)
SELECT owner, song+1, song+1, song / 10 + 1,
       CASE WHEN i % 5 = 0 THEN 500 ELSE song / 10 + 1 END,
       1609459200000 + (i / 2) * 120000, 120000, i % 47 = 0, i % 59 = 0
FROM plays;
INSERT INTO listen_artists (listen_id, position, artist_id) SELECT id, 0, primary_artist_id FROM listens;
INSERT INTO listen_artists (listen_id, position, artist_id)
SELECT id, 1, 1 + (album_id * 3) % 500 FROM listens WHERE id % 4 = 0;
INSERT INTO listen_artists (listen_id, position, artist_id)
SELECT listen_id, 2, artist_id FROM listen_artists WHERE position = 1 AND listen_id % 28 = 0;
ANALYZE;
