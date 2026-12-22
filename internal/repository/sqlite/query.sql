-- ============================================================================
-- Users & Library Access
-- ============================================================================

-- name: CreateUser :one
INSERT INTO users (
    uuid, username, email, display_name, password_hash,
    role, is_approved, is_disabled, avatar_url, permissions_json,
    created_at, updated_at, last_login_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?
)
RETURNING *;

-- name: UpdateUser :exec
UPDATE users
SET username = ?,
    email = ?,
    display_name = ?,
    role = ?,
    is_approved = ?,
    is_disabled = ?,
    avatar_url = ?,
    permissions_json = ?,
    updated_at = ?
WHERE id = ?;

-- name: UpdateUserPassword :exec
UPDATE users
SET password_hash = ?,
    updated_at = ?
WHERE id = ?;

-- name: UpdateUserLastLogin :exec
UPDATE users
SET last_login_at = ?,
    updated_at = ?
WHERE id = ?;

-- name: DeleteUser :exec
DELETE FROM users
WHERE id = ?;

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = ?;

-- name: GetUserByUUID :one
SELECT * FROM users
WHERE uuid = ?;

-- name: GetUserByUsername :one
SELECT * FROM users
WHERE username = ?;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE lower(email) = lower(?) AND email IS NOT NULL AND email != ''
LIMIT 1;

-- name: GetAdminUser :one
SELECT * FROM users
WHERE role = 0
ORDER BY id ASC
LIMIT 1;

-- name: GetAllUsers :many
SELECT * FROM users
ORDER BY id ASC;

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: DeleteUserLibraryAccess :exec
DELETE FROM user_library_access
WHERE user_id = ?;

-- name: AddUserLibraryAccess :exec
INSERT OR IGNORE INTO user_library_access (user_id, library_id)
VALUES (?, ?);

-- name: GetUserLibraryAccess :many
SELECT library_id FROM user_library_access
WHERE user_id = ?
ORDER BY library_id ASC;

-- ============================================================================
-- OAuth Identities
-- ============================================================================

-- name: CreateOAuthIdentity :one
INSERT INTO oauth_identities (
    user_id, provider, provider_user_id, email, display_name, avatar_url, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetOAuthByProviderUser :one
SELECT * FROM oauth_identities
WHERE provider = ? AND provider_user_id = ?;

-- name: GetOAuthByUserID :many
SELECT * FROM oauth_identities
WHERE user_id = ?
ORDER BY id ASC;

-- name: DeleteOAuthByUserAndProvider :exec
DELETE FROM oauth_identities
WHERE user_id = ? AND provider = ?;

-- ============================================================================
-- Invites
-- ============================================================================

-- name: CreateInvite :one
INSERT INTO invites (
    token, email, created_by, role, permissions_json, library_ids_json,
    max_uses, use_count, expires_at, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?
)
RETURNING *;

-- name: GetInviteByToken :one
SELECT * FROM invites
WHERE token = ?;

-- name: GetInviteByID :one
SELECT * FROM invites
WHERE id = ?;

-- name: GetAllInvites :many
SELECT * FROM invites
ORDER BY created_at DESC, id DESC;

-- name: IncrementInviteUseCount :execrows
UPDATE invites
SET use_count = use_count + 1
WHERE id = ? AND (max_uses <= 0 OR use_count < max_uses);

-- name: DeleteInvite :exec
DELETE FROM invites
WHERE id = ?;

-- ============================================================================
-- Jellyfin App Passwords
-- ============================================================================

-- name: CreateAppPassword :one
INSERT INTO jellyfin_app_passwords (
    uuid, user_id, name, password_hash, last_used_at, created_at, revoked_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetAppPasswordByID :one
SELECT * FROM jellyfin_app_passwords
WHERE id = ?;

-- name: GetAppPasswordsByUserID :many
SELECT * FROM jellyfin_app_passwords
WHERE user_id = ?
ORDER BY created_at DESC, id DESC;

-- name: GetActiveAppPasswordsByUserID :many
SELECT * FROM jellyfin_app_passwords
WHERE user_id = ? AND revoked_at IS NULL
ORDER BY created_at DESC, id DESC;

-- name: UpdateAppPasswordLastUsed :exec
UPDATE jellyfin_app_passwords
SET last_used_at = ?
WHERE id = ?;

-- name: RevokeAppPassword :exec
UPDATE jellyfin_app_passwords
SET revoked_at = ?
WHERE id = ? AND revoked_at IS NULL;

-- name: DeleteAppPassword :exec
DELETE FROM jellyfin_app_passwords
WHERE id = ?;

-- ============================================================================
-- Sessions
-- ============================================================================

-- name: CreateSession :one
INSERT INTO sessions (
    id, user_id, session_type, app_password_id, token_hash,
    access_token, refresh_token, device_id, device_name,
    client_name, client_version, remote_addr,
    created_at, last_activity_at, access_expires_at, refresh_expires_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?, ?
)
RETURNING *;

-- name: GetSessionByID :one
SELECT * FROM sessions
WHERE id = ?;

-- name: GetSessionByTokenHash :one
SELECT * FROM sessions
WHERE token_hash = ?
LIMIT 1;

-- name: GetSessionsByUserID :many
SELECT * FROM sessions
WHERE user_id = ?
ORDER BY last_activity_at DESC;

-- name: GetActiveJellyfinSessions :many
SELECT * FROM sessions
WHERE session_type = 'jellyfin' AND refresh_expires_at > ?
ORDER BY last_activity_at DESC;

-- name: TouchSessionActivity :exec
UPDATE sessions
SET last_activity_at = ?
WHERE id = ?;

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE id = ?;

-- name: DeleteSessionsByUserID :exec
DELETE FROM sessions
WHERE user_id = ?;

-- name: DeleteSessionsByAppPasswordID :exec
DELETE FROM sessions
WHERE app_password_id = ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions
WHERE refresh_expires_at < ?;

-- ============================================================================
-- Media Libraries
-- ============================================================================

-- name: CreateMediaLibrary :one
INSERT INTO media_libraries (
    uuid, name, description, device_path, media_type, owner_id,
    scan_enabled, last_scanned_at, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?
)
RETURNING *;

-- name: UpdateMediaLibrary :exec
UPDATE media_libraries
SET name = ?,
    description = ?,
    device_path = ?,
    media_type = ?,
    scan_enabled = ?
WHERE id = ?;

-- name: UpdateMediaLibraryLastScanned :exec
UPDATE media_libraries
SET last_scanned_at = ?
WHERE id = ?;

-- name: DeleteMediaLibrary :exec
DELETE FROM media_libraries
WHERE id = ?;

-- name: GetAllMediaLibraries :many
SELECT * FROM media_libraries
ORDER BY id ASC;

-- name: GetMediaLibraryByID :one
SELECT * FROM media_libraries
WHERE id = ?;

-- name: GetMediaLibraryByUUID :one
SELECT * FROM media_libraries
WHERE uuid = ?;

-- name: GetAccessibleMediaLibrariesByUser :many
SELECT l.*
FROM media_libraries l
INNER JOIN user_library_access ula ON ula.library_id = l.id
WHERE ula.user_id = ?
ORDER BY l.id ASC;

-- ============================================================================
-- Media Items
-- ============================================================================

-- name: InsertMediaItem :one
INSERT INTO media_items (
    uuid, library_id, parent_id, series_id, media_type,
    title, original_title, sort_title, overview, tagline,
    year, premiere_date, official_rating, community_rating, runtime_ticks,
    season_number, episode_number, file_path, file_size, container,
    video_codec, audio_codec, width, height, bitrate,
    genres_json, studios_json, people_json,
    tmdb_id, imdb_id, tvdb_id, added_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?, ?, ?
)
RETURNING *;

-- name: UpsertMediaItemByFilePath :one
INSERT INTO media_items (
    uuid, library_id, parent_id, series_id, media_type,
    title, original_title, sort_title, overview, tagline,
    year, premiere_date, official_rating, community_rating, runtime_ticks,
    season_number, episode_number, file_path, file_size, container,
    video_codec, audio_codec, width, height, bitrate,
    genres_json, studios_json, people_json,
    tmdb_id, imdb_id, tvdb_id, added_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?, ?, ?
)
ON CONFLICT(file_path) DO UPDATE SET
    library_id = excluded.library_id,
    parent_id = excluded.parent_id,
    series_id = excluded.series_id,
    media_type = excluded.media_type,
    title = excluded.title,
    original_title = excluded.original_title,
    sort_title = excluded.sort_title,
    overview = excluded.overview,
    tagline = excluded.tagline,
    year = excluded.year,
    premiere_date = excluded.premiere_date,
    official_rating = excluded.official_rating,
    community_rating = excluded.community_rating,
    runtime_ticks = excluded.runtime_ticks,
    season_number = excluded.season_number,
    episode_number = excluded.episode_number,
    file_size = excluded.file_size,
    container = excluded.container,
    video_codec = excluded.video_codec,
    audio_codec = excluded.audio_codec,
    width = excluded.width,
    height = excluded.height,
    bitrate = excluded.bitrate,
    genres_json = excluded.genres_json,
    studios_json = excluded.studios_json,
    people_json = excluded.people_json,
    tmdb_id = excluded.tmdb_id,
    imdb_id = excluded.imdb_id,
    tvdb_id = excluded.tvdb_id,
    updated_at = excluded.updated_at
RETURNING *;

-- name: UpdateMediaItem :one
UPDATE media_items
SET library_id = ?,
    parent_id = ?,
    series_id = ?,
    media_type = ?,
    title = ?,
    original_title = ?,
    sort_title = ?,
    overview = ?,
    tagline = ?,
    year = ?,
    premiere_date = ?,
    official_rating = ?,
    community_rating = ?,
    runtime_ticks = ?,
    season_number = ?,
    episode_number = ?,
    file_path = ?,
    file_size = ?,
    container = ?,
    video_codec = ?,
    audio_codec = ?,
    width = ?,
    height = ?,
    bitrate = ?,
    genres_json = ?,
    studios_json = ?,
    people_json = ?,
    tmdb_id = ?,
    imdb_id = ?,
    tvdb_id = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteMediaItem :exec
DELETE FROM media_items
WHERE id = ?;

-- name: DeleteMediaItemsByLibraryTypes :execrows
DELETE FROM media_items
WHERE library_id = ?
  AND media_type IN ('movie', 'episode');

-- name: DeleteMediaItemsByFilePathNotIn :execrows
DELETE FROM media_items
WHERE library_id = ?
  AND media_type IN ('movie', 'episode')
  AND (file_path IS NULL OR file_path NOT IN (sqlc.slice('existing_paths')));

-- name: DeleteEmptySeasonsInLibrary :execrows
DELETE FROM media_items
WHERE media_items.library_id = ?
  AND media_items.media_type = 'season'
  AND NOT EXISTS (
      SELECT 1 FROM media_items e
      WHERE e.parent_id = media_items.id AND e.media_type = 'episode'
  );

-- name: DeleteEmptySeriesInLibrary :execrows
DELETE FROM media_items
WHERE media_items.library_id = ?
  AND media_items.media_type = 'series'
  AND NOT EXISTS (
      SELECT 1 FROM media_items c
      WHERE (c.series_id = media_items.id OR c.parent_id = media_items.id)
        AND c.media_type IN ('season', 'episode')
  );

-- name: GetMediaItemByID :one
SELECT * FROM media_items
WHERE id = ?;

-- name: GetMediaItemByUUID :one
SELECT * FROM media_items
WHERE uuid = ?;

-- name: GetMediaItemByFilePath :one
SELECT * FROM media_items
WHERE file_path = ?;

-- name: GetMediaItemsByLibraryID :many
SELECT * FROM media_items
WHERE library_id = ?
ORDER BY sort_title ASC, id ASC;

-- name: GetMediaItemsByParentID :many
SELECT * FROM media_items
WHERE parent_id = ?
ORDER BY COALESCE(season_number, 0) ASC, COALESCE(episode_number, 0) ASC, sort_title ASC, id ASC;

-- name: GetMediaItemsBySeriesID :many
SELECT * FROM media_items
WHERE series_id = ?
ORDER BY COALESCE(season_number, 0) ASC, COALESCE(episode_number, 0) ASC, id ASC;

-- name: FindSeason :one
SELECT * FROM media_items
WHERE series_id = ? AND media_type = 'season' AND season_number = ?
LIMIT 1;

-- name: FindSeriesByPath :one
SELECT * FROM media_items
WHERE library_id = ? AND media_type = 'series' AND file_path = ?
LIMIT 1;

-- ============================================================================
-- Media Streams
-- ============================================================================

-- name: DeleteMediaStreamsByItemID :exec
DELETE FROM media_streams
WHERE item_id = ?;

-- name: CreateMediaStream :one
INSERT INTO media_streams (
    item_id, stream_index, stream_type, codec, profile, language, title,
    is_default, is_forced, is_external, external_path,
    channels, sample_rate, bitrate, width, height, pixel_format
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetMediaStreamsByItemID :many
SELECT * FROM media_streams
WHERE item_id = ?
ORDER BY stream_index ASC, id ASC;

-- name: GetMediaStreamByItemAndIndex :one
SELECT * FROM media_streams
WHERE item_id = ? AND stream_index = ?
LIMIT 1;

-- ============================================================================
-- Artwork
-- ============================================================================

-- name: UpsertArtwork :one
INSERT INTO artwork (
    item_id, artwork_type, source_url, local_path, blurhash, width, height, tag
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(item_id, artwork_type) DO UPDATE SET
    source_url = excluded.source_url,
    local_path = excluded.local_path,
    blurhash = excluded.blurhash,
    width = excluded.width,
    height = excluded.height,
    tag = excluded.tag
RETURNING *;

-- name: GetArtworkByItemID :many
SELECT * FROM artwork
WHERE item_id = ?
ORDER BY id ASC;

-- name: GetArtworkByItemIDs :many
SELECT * FROM artwork
WHERE item_id IN (sqlc.slice('item_ids'))
ORDER BY item_id ASC, id ASC;

-- name: GetArtworkByItemAndType :one
SELECT * FROM artwork
WHERE item_id = ? AND artwork_type = ?;

-- name: DeleteArtworkByItemID :exec
DELETE FROM artwork
WHERE item_id = ?;

-- ============================================================================
-- User Media State
-- ============================================================================

-- name: UpsertUserMediaState :exec
INSERT INTO user_media_state (
    user_id, item_id, position_ticks, played, play_count, is_favorite, last_played_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    position_ticks = excluded.position_ticks,
    played = excluded.played,
    play_count = excluded.play_count,
    is_favorite = excluded.is_favorite,
    last_played_at = excluded.last_played_at;

-- name: GetUserMediaState :one
SELECT * FROM user_media_state
WHERE user_id = ? AND item_id = ?;

-- name: GetUserMediaStatesByItemIDs :many
SELECT * FROM user_media_state
WHERE user_id = ? AND item_id IN (sqlc.slice('item_ids'));

-- name: MarkItemPlayed :exec
INSERT INTO user_media_state (
    user_id, item_id, position_ticks, played, play_count, is_favorite, last_played_at
) VALUES (
    ?, ?, 0, 1, 1, 0, ?
)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    played = 1,
    position_ticks = 0,
    play_count = user_media_state.play_count + 1,
    last_played_at = excluded.last_played_at;

-- name: MarkItemUnplayed :exec
INSERT INTO user_media_state (
    user_id, item_id, position_ticks, played, play_count, is_favorite, last_played_at
) VALUES (
    ?, ?, 0, 0, 0, 0, NULL
)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    played = 0;

-- name: SetItemFavorite :exec
INSERT INTO user_media_state (
    user_id, item_id, position_ticks, played, play_count, is_favorite, last_played_at
) VALUES (
    ?, ?, 0, 0, 0, ?, NULL
)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    is_favorite = excluded.is_favorite;

-- name: UpdateItemPosition :exec
INSERT INTO user_media_state (
    user_id, item_id, position_ticks, played, play_count, is_favorite, last_played_at
) VALUES (
    ?, ?, ?, 0, 0, 0, ?
)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    position_ticks = excluded.position_ticks,
    last_played_at = excluded.last_played_at;

-- ============================================================================
-- Collections & Collection Items
-- ============================================================================

-- name: CreateCollection :one
INSERT INTO collections (uuid, name, overview, created_by, created_at)
VALUES (?, ?, ?, ?, ?)
RETURNING *;

-- name: GetCollectionByID :one
SELECT * FROM collections
WHERE id = ?;

-- name: GetCollectionByUUID :one
SELECT * FROM collections
WHERE uuid = ?;

-- name: GetAllCollections :many
SELECT * FROM collections
ORDER BY name ASC, id ASC;

-- name: DeleteCollection :exec
DELETE FROM collections
WHERE id = ?;

-- name: GetCollectionMaxSortOrder :one
SELECT CAST(COALESCE(MAX(sort_order), -1) AS INTEGER) FROM collection_items
WHERE collection_id = ?;

-- name: AddCollectionItem :exec
INSERT OR IGNORE INTO collection_items (collection_id, item_id, sort_order)
VALUES (?, ?, ?);

-- name: RemoveCollectionItems :exec
DELETE FROM collection_items
WHERE collection_id = ? AND item_id IN (sqlc.slice('item_ids'));

-- name: GetCollectionItems :many
SELECT m.*
FROM media_items m
INNER JOIN collection_items ci ON ci.item_id = m.id
WHERE ci.collection_id = ?
ORDER BY ci.sort_order ASC, m.id ASC;

-- ============================================================================
-- Playlists & Playlist Items
-- ============================================================================

-- name: CreatePlaylist :one
INSERT INTO playlists (uuid, name, owner_id, media_type, created_at)
VALUES (?, ?, ?, ?, ?)
RETURNING *;

-- name: GetPlaylistByID :one
SELECT * FROM playlists
WHERE id = ?;

-- name: GetPlaylistByUUID :one
SELECT * FROM playlists
WHERE uuid = ?;

-- name: GetPlaylistsByOwner :many
SELECT * FROM playlists
WHERE owner_id = ?
ORDER BY name ASC, id ASC;

-- name: DeletePlaylist :exec
DELETE FROM playlists
WHERE id = ?;

-- name: GetPlaylistMaxSortOrder :one
SELECT CAST(COALESCE(MAX(sort_order), -1) AS INTEGER) FROM playlist_items
WHERE playlist_id = ?;

-- name: AddPlaylistItem :exec
INSERT INTO playlist_items (playlist_id, item_id, sort_order)
VALUES (?, ?, ?);

-- name: RemovePlaylistItems :exec
DELETE FROM playlist_items
WHERE playlist_id = ? AND item_id IN (sqlc.slice('item_ids'));

-- name: GetPlaylistItems :many
SELECT m.*
FROM media_items m
INNER JOIN playlist_items pi ON pi.item_id = m.id
WHERE pi.playlist_id = ?
ORDER BY pi.sort_order ASC, pi.id ASC;

-- ============================================================================
-- Activity Logs & Playback History
-- ============================================================================

-- name: CreateActivityLog :one
INSERT INTO activity_logs (
    user_id, event_type, item_id, message, severity, metadata_json, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: CountActivityLogs :one
SELECT count(*) FROM activity_logs;

-- name: ListActivityLogs :many
SELECT
    al.id,
    al.user_id,
    COALESCE(u.username, '') AS username,
    al.event_type,
    al.item_id,
    al.message,
    al.severity,
    al.metadata_json,
    al.created_at
FROM activity_logs al
LEFT JOIN users u ON u.id = al.user_id
ORDER BY al.created_at DESC, al.id DESC
LIMIT ? OFFSET ?;

-- name: CreatePlaybackHistory :one
INSERT INTO playback_history (
    user_id, item_id, client_name, device_name, play_method, started_at, ended_at, duration_seconds
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: FinishPlaybackHistory :exec
UPDATE playback_history
SET ended_at = ?,
    duration_seconds = ?
WHERE id = ?;

-- name: CountPlaybackHistoryByUser :one
SELECT count(*) FROM playback_history
WHERE user_id = ?;

-- name: GetPlaybackHistoryByUser :many
SELECT
    ph.id,
    ph.user_id,
    COALESCE(u.username, '') AS username,
    ph.item_id,
    COALESCE(m.title, '') AS item_title,
    COALESCE(m.media_type, '') AS media_type,
    ph.client_name,
    ph.device_name,
    ph.play_method,
    ph.started_at,
    ph.ended_at,
    ph.duration_seconds
FROM playback_history ph
INNER JOIN media_items m ON m.id = ph.item_id
LEFT JOIN users u ON u.id = ph.user_id
WHERE ph.user_id = ?
ORDER BY ph.started_at DESC, ph.id DESC
LIMIT ? OFFSET ?;

-- name: GetPlaybackSummaryAll :one
SELECT
    count(*) AS total_plays,
    CAST(COALESCE(SUM(duration_seconds), 0) AS INTEGER) AS total_watch_seconds,
    count(DISTINCT user_id) AS active_users
FROM playback_history;

-- name: GetPlaybackSummarySince :one
SELECT
    count(*) AS total_plays,
    CAST(COALESCE(SUM(duration_seconds), 0) AS INTEGER) AS total_watch_seconds,
    count(DISTINCT user_id) AS active_users
FROM playback_history
WHERE started_at >= ?;

-- name: GetTopPlayedItemsAll :many
SELECT
    ph.item_id,
    m.uuid,
    m.title,
    m.media_type,
    count(*) AS play_count,
    CAST(COALESCE(SUM(ph.duration_seconds), 0) AS INTEGER) AS total_seconds
FROM playback_history ph
INNER JOIN media_items m ON m.id = ph.item_id
GROUP BY ph.item_id
ORDER BY play_count DESC, total_seconds DESC
LIMIT 10;

-- name: GetTopPlayedItemsSince :many
SELECT
    ph.item_id,
    m.uuid,
    m.title,
    m.media_type,
    count(*) AS play_count,
    CAST(COALESCE(SUM(ph.duration_seconds), 0) AS INTEGER) AS total_seconds
FROM playback_history ph
INNER JOIN media_items m ON m.id = ph.item_id
WHERE ph.started_at >= ?
GROUP BY ph.item_id
ORDER BY play_count DESC, total_seconds DESC
LIMIT 10;

-- name: GetPlaysByUserAll :many
SELECT
    ph.user_id,
    u.username,
    count(*) AS play_count,
    CAST(COALESCE(SUM(ph.duration_seconds), 0) AS INTEGER) AS total_seconds
FROM playback_history ph
INNER JOIN users u ON u.id = ph.user_id
GROUP BY ph.user_id
ORDER BY play_count DESC, total_seconds DESC
LIMIT 20;

-- name: GetPlaysByUserSince :many
SELECT
    ph.user_id,
    u.username,
    count(*) AS play_count,
    CAST(COALESCE(SUM(ph.duration_seconds), 0) AS INTEGER) AS total_seconds
FROM playback_history ph
INNER JOIN users u ON u.id = ph.user_id
WHERE ph.started_at >= ?
GROUP BY ph.user_id
ORDER BY play_count DESC, total_seconds DESC
LIMIT 20;

-- ============================================================================
-- Display Preferences
-- ============================================================================

-- name: UpsertDisplayPreference :exec
INSERT INTO display_preferences (id, user_id, client, data_json, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(id, user_id, client) DO UPDATE SET
    data_json = excluded.data_json,
    updated_at = excluded.updated_at;

-- name: GetDisplayPreference :one
SELECT * FROM display_preferences
WHERE id = ? AND user_id = ? AND client = ?;
