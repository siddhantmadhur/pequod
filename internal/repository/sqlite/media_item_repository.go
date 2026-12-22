package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type mediaItemRepository struct {
	db      *sql.DB
	queries *Queries
}

func NewMediaItemRepository(db *sql.DB) repository.MediaItemRepository {
	return &mediaItemRepository{
		db:      db,
		queries: New(db),
	}
}

func (r *mediaItemRepository) Upsert(ctx context.Context, item *domain.MediaItem) (*domain.MediaItem, error) {
	now := time.Now().UTC()
	addedAt := item.AddedAt
	if addedAt.IsZero() {
		addedAt = now
	}
	updatedAt := item.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = now
	}
	sortTitle := item.SortTitle
	if sortTitle == "" {
		sortTitle = item.Title
	}
	itemUUID := item.UUID
	if itemUUID == "" {
		itemUUID = domain.NewUUID()
	}

	genresJSON, studiosJSON, peopleJSON, err := marshalMediaMetadata(item)
	if err != nil {
		return nil, err
	}

	isSeason := item.MediaType == domain.MediaTypeSeason
	isEpisode := item.MediaType == domain.MediaTypeEpisode
	seasonValid := isSeason || isEpisode || item.SeasonNumber != 0
	episodeValid := isEpisode || item.EpisodeNumber != 0

	if isSeason {
		// Invariant: season rows MUST store file_path = NULL.
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer func() { _ = tx.Rollback() }()
		qtx := r.queries.WithTx(tx)

		var existingID int64
		if item.SeriesID != nil {
			existing, findErr := qtx.FindSeason(ctx, FindSeasonParams{
				SeriesID:     toNullInt64Ptr(item.SeriesID),
				SeasonNumber: sql.NullInt64{Int64: int64(item.SeasonNumber), Valid: true},
			})
			if findErr == nil {
				existingID = existing.ID
			} else if !errors.Is(findErr, sql.ErrNoRows) {
				return nil, findErr
			}
		} else if item.ID > 0 {
			existingID = item.ID
		}

		var row MediaItem
		if existingID > 0 {
			row, err = qtx.UpdateMediaItem(ctx, UpdateMediaItemParams{
				LibraryID:       item.LibraryID,
				ParentID:        toNullInt64Ptr(item.ParentID),
				SeriesID:        toNullInt64Ptr(item.SeriesID),
				MediaType:       item.MediaType,
				Title:           item.Title,
				OriginalTitle:   toNullString(item.OriginalTitle),
				SortTitle:       sortTitle,
				Overview:        toNullString(item.Overview),
				Tagline:         toNullString(item.Tagline),
				Year:            toNullInt64Val(item.Year, item.Year != 0),
				PremiereDate:    toNullString(item.PremiereDate),
				OfficialRating:  toNullString(item.OfficialRating),
				CommunityRating: toNullFloat64Val(item.CommunityRating, item.CommunityRating != 0),
				RuntimeTicks:    item.RuntimeTicks,
				SeasonNumber:    toNullInt64Val(item.SeasonNumber, seasonValid),
				EpisodeNumber:   toNullInt64Val(item.EpisodeNumber, episodeValid),
				FilePath:        sql.NullString{Valid: false},
				FileSize:        item.FileSize,
				Container:       toNullString(item.Container),
				VideoCodec:      toNullString(item.VideoCodec),
				AudioCodec:      toNullString(item.AudioCodec),
				Width:           int64(item.Width),
				Height:          int64(item.Height),
				Bitrate:         item.Bitrate,
				GenresJson:      genresJSON,
				StudiosJson:     studiosJSON,
				PeopleJson:      peopleJSON,
				TmdbID:          toNullInt64Ptr(item.TMDBID),
				ImdbID:          toNullString(item.IMDBID),
				TvdbID:          toNullInt64Ptr(item.TVDBID),
				UpdatedAt:       updatedAt,
				ID:              existingID,
			})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}

		if existingID == 0 || errors.Is(err, sql.ErrNoRows) {
			row, err = qtx.InsertMediaItem(ctx, InsertMediaItemParams{
				Uuid:            itemUUID,
				LibraryID:       item.LibraryID,
				ParentID:        toNullInt64Ptr(item.ParentID),
				SeriesID:        toNullInt64Ptr(item.SeriesID),
				MediaType:       item.MediaType,
				Title:           item.Title,
				OriginalTitle:   toNullString(item.OriginalTitle),
				SortTitle:       sortTitle,
				Overview:        toNullString(item.Overview),
				Tagline:         toNullString(item.Tagline),
				Year:            toNullInt64Val(item.Year, item.Year != 0),
				PremiereDate:    toNullString(item.PremiereDate),
				OfficialRating:  toNullString(item.OfficialRating),
				CommunityRating: toNullFloat64Val(item.CommunityRating, item.CommunityRating != 0),
				RuntimeTicks:    item.RuntimeTicks,
				SeasonNumber:    toNullInt64Val(item.SeasonNumber, seasonValid),
				EpisodeNumber:   toNullInt64Val(item.EpisodeNumber, episodeValid),
				FilePath:        sql.NullString{Valid: false},
				FileSize:        item.FileSize,
				Container:       toNullString(item.Container),
				VideoCodec:      toNullString(item.VideoCodec),
				AudioCodec:      toNullString(item.AudioCodec),
				Width:           int64(item.Width),
				Height:          int64(item.Height),
				Bitrate:         item.Bitrate,
				GenresJson:      genresJSON,
				StudiosJson:     studiosJSON,
				PeopleJson:      peopleJSON,
				TmdbID:          toNullInt64Ptr(item.TMDBID),
				ImdbID:          toNullString(item.IMDBID),
				TvdbID:          toNullInt64Ptr(item.TVDBID),
				AddedAt:         addedAt,
				UpdatedAt:       updatedAt,
			})
			if err != nil {
				return nil, err
			}
		}

		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return toDomainMediaItem(row), nil
	}

	if item.ID > 0 {
		row, err := r.queries.UpdateMediaItem(ctx, UpdateMediaItemParams{
			LibraryID:       item.LibraryID,
			ParentID:        toNullInt64Ptr(item.ParentID),
			SeriesID:        toNullInt64Ptr(item.SeriesID),
			MediaType:       item.MediaType,
			Title:           item.Title,
			OriginalTitle:   toNullString(item.OriginalTitle),
			SortTitle:       sortTitle,
			Overview:        toNullString(item.Overview),
			Tagline:         toNullString(item.Tagline),
			Year:            toNullInt64Val(item.Year, item.Year != 0),
			PremiereDate:    toNullString(item.PremiereDate),
			OfficialRating:  toNullString(item.OfficialRating),
			CommunityRating: toNullFloat64Val(item.CommunityRating, item.CommunityRating != 0),
			RuntimeTicks:    item.RuntimeTicks,
			SeasonNumber:    toNullInt64Val(item.SeasonNumber, seasonValid),
			EpisodeNumber:   toNullInt64Val(item.EpisodeNumber, episodeValid),
			FilePath:        toNullString(item.FilePath),
			FileSize:        item.FileSize,
			Container:       toNullString(item.Container),
			VideoCodec:      toNullString(item.VideoCodec),
			AudioCodec:      toNullString(item.AudioCodec),
			Width:           int64(item.Width),
			Height:          int64(item.Height),
			Bitrate:         item.Bitrate,
			GenresJson:      genresJSON,
			StudiosJson:     studiosJSON,
			PeopleJson:      peopleJSON,
			TmdbID:          toNullInt64Ptr(item.TMDBID),
			ImdbID:          toNullString(item.IMDBID),
			TvdbID:          toNullInt64Ptr(item.TVDBID),
			UpdatedAt:       updatedAt,
			ID:              item.ID,
		})
		if err == nil {
			return toDomainMediaItem(row), nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if item.FilePath != "" {
		row, err := r.queries.UpsertMediaItemByFilePath(ctx, UpsertMediaItemByFilePathParams{
			Uuid:            itemUUID,
			LibraryID:       item.LibraryID,
			ParentID:        toNullInt64Ptr(item.ParentID),
			SeriesID:        toNullInt64Ptr(item.SeriesID),
			MediaType:       item.MediaType,
			Title:           item.Title,
			OriginalTitle:   toNullString(item.OriginalTitle),
			SortTitle:       sortTitle,
			Overview:        toNullString(item.Overview),
			Tagline:         toNullString(item.Tagline),
			Year:            toNullInt64Val(item.Year, item.Year != 0),
			PremiereDate:    toNullString(item.PremiereDate),
			OfficialRating:  toNullString(item.OfficialRating),
			CommunityRating: toNullFloat64Val(item.CommunityRating, item.CommunityRating != 0),
			RuntimeTicks:    item.RuntimeTicks,
			SeasonNumber:    toNullInt64Val(item.SeasonNumber, seasonValid),
			EpisodeNumber:   toNullInt64Val(item.EpisodeNumber, episodeValid),
			FilePath:        sql.NullString{String: item.FilePath, Valid: true},
			FileSize:        item.FileSize,
			Container:       toNullString(item.Container),
			VideoCodec:      toNullString(item.VideoCodec),
			AudioCodec:      toNullString(item.AudioCodec),
			Width:           int64(item.Width),
			Height:          int64(item.Height),
			Bitrate:         item.Bitrate,
			GenresJson:      genresJSON,
			StudiosJson:     studiosJSON,
			PeopleJson:      peopleJSON,
			TmdbID:          toNullInt64Ptr(item.TMDBID),
			ImdbID:          toNullString(item.IMDBID),
			TvdbID:          toNullInt64Ptr(item.TVDBID),
			AddedAt:         addedAt,
			UpdatedAt:       updatedAt,
		})
		if err != nil {
			return nil, err
		}
		return toDomainMediaItem(row), nil
	}

	row, err := r.queries.InsertMediaItem(ctx, InsertMediaItemParams{
		Uuid:            itemUUID,
		LibraryID:       item.LibraryID,
		ParentID:        toNullInt64Ptr(item.ParentID),
		SeriesID:        toNullInt64Ptr(item.SeriesID),
		MediaType:       item.MediaType,
		Title:           item.Title,
		OriginalTitle:   toNullString(item.OriginalTitle),
		SortTitle:       sortTitle,
		Overview:        toNullString(item.Overview),
		Tagline:         toNullString(item.Tagline),
		Year:            toNullInt64Val(item.Year, item.Year != 0),
		PremiereDate:    toNullString(item.PremiereDate),
		OfficialRating:  toNullString(item.OfficialRating),
		CommunityRating: toNullFloat64Val(item.CommunityRating, item.CommunityRating != 0),
		RuntimeTicks:    item.RuntimeTicks,
		SeasonNumber:    toNullInt64Val(item.SeasonNumber, seasonValid),
		EpisodeNumber:   toNullInt64Val(item.EpisodeNumber, episodeValid),
		FilePath:        sql.NullString{Valid: false},
		FileSize:        item.FileSize,
		Container:       toNullString(item.Container),
		VideoCodec:      toNullString(item.VideoCodec),
		AudioCodec:      toNullString(item.AudioCodec),
		Width:           int64(item.Width),
		Height:          int64(item.Height),
		Bitrate:         item.Bitrate,
		GenresJson:      genresJSON,
		StudiosJson:     studiosJSON,
		PeopleJson:      peopleJSON,
		TmdbID:          toNullInt64Ptr(item.TMDBID),
		ImdbID:          toNullString(item.IMDBID),
		TvdbID:          toNullInt64Ptr(item.TVDBID),
		AddedAt:         addedAt,
		UpdatedAt:       updatedAt,
	})
	if err != nil {
		return nil, err
	}
	return toDomainMediaItem(row), nil
}

func (r *mediaItemRepository) Update(ctx context.Context, item *domain.MediaItem) error {
	updatedAt := item.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	sortTitle := item.SortTitle
	if sortTitle == "" {
		sortTitle = item.Title
	}
	genresJSON, studiosJSON, peopleJSON, err := marshalMediaMetadata(item)
	if err != nil {
		return err
	}

	isSeason := item.MediaType == domain.MediaTypeSeason
	isEpisode := item.MediaType == domain.MediaTypeEpisode
	seasonValid := isSeason || isEpisode || item.SeasonNumber != 0
	episodeValid := isEpisode || item.EpisodeNumber != 0

	filePath := toNullString(item.FilePath)
	if isSeason {
		filePath = sql.NullString{Valid: false}
	}

	_, err = r.queries.UpdateMediaItem(ctx, UpdateMediaItemParams{
		LibraryID:       item.LibraryID,
		ParentID:        toNullInt64Ptr(item.ParentID),
		SeriesID:        toNullInt64Ptr(item.SeriesID),
		MediaType:       item.MediaType,
		Title:           item.Title,
		OriginalTitle:   toNullString(item.OriginalTitle),
		SortTitle:       sortTitle,
		Overview:        toNullString(item.Overview),
		Tagline:         toNullString(item.Tagline),
		Year:            toNullInt64Val(item.Year, item.Year != 0),
		PremiereDate:    toNullString(item.PremiereDate),
		OfficialRating:  toNullString(item.OfficialRating),
		CommunityRating: toNullFloat64Val(item.CommunityRating, item.CommunityRating != 0),
		RuntimeTicks:    item.RuntimeTicks,
		SeasonNumber:    toNullInt64Val(item.SeasonNumber, seasonValid),
		EpisodeNumber:   toNullInt64Val(item.EpisodeNumber, episodeValid),
		FilePath:        filePath,
		FileSize:        item.FileSize,
		Container:       toNullString(item.Container),
		VideoCodec:      toNullString(item.VideoCodec),
		AudioCodec:      toNullString(item.AudioCodec),
		Width:           int64(item.Width),
		Height:          int64(item.Height),
		Bitrate:         item.Bitrate,
		GenresJson:      genresJSON,
		StudiosJson:     studiosJSON,
		PeopleJson:      peopleJSON,
		TmdbID:          toNullInt64Ptr(item.TMDBID),
		ImdbID:          toNullString(item.IMDBID),
		TvdbID:          toNullInt64Ptr(item.TVDBID),
		UpdatedAt:       updatedAt,
		ID:              item.ID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (r *mediaItemRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeleteMediaItem(ctx, id)
}

func (r *mediaItemRepository) DeleteByFilePathNotIn(ctx context.Context, libraryID int64, existingPaths []string) (int64, error) {
	if len(existingPaths) == 0 {
		return r.queries.DeleteMediaItemsByLibraryTypes(ctx, libraryID)
	}
	nullPaths := make([]sql.NullString, 0, len(existingPaths))
	for _, p := range existingPaths {
		nullPaths = append(nullPaths, sql.NullString{String: p, Valid: true})
	}
	return r.queries.DeleteMediaItemsByFilePathNotIn(ctx, DeleteMediaItemsByFilePathNotInParams{
		LibraryID:     libraryID,
		ExistingPaths: nullPaths,
	})
}

func (r *mediaItemRepository) DeleteEmptyContainers(ctx context.Context, libraryID int64) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	qtx := r.queries.WithTx(tx)

	seasonsDeleted, err := qtx.DeleteEmptySeasonsInLibrary(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	seriesDeleted, err := qtx.DeleteEmptySeriesInLibrary(ctx, libraryID)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return seasonsDeleted + seriesDeleted, nil
}

func (r *mediaItemRepository) GetByID(ctx context.Context, id int64) (*domain.MediaItem, error) {
	row, err := r.queries.GetMediaItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	item := toDomainMediaItem(row)
	r.hydrateRelations(ctx, item)
	return item, nil
}

func (r *mediaItemRepository) GetByUUID(ctx context.Context, uuid string) (*domain.MediaItem, error) {
	row, err := r.queries.GetMediaItemByUUID(ctx, uuid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	item := toDomainMediaItem(row)
	r.hydrateRelations(ctx, item)
	return item, nil
}

func (r *mediaItemRepository) GetByFilePath(ctx context.Context, filePath string) (*domain.MediaItem, error) {
	if filePath == "" {
		return nil, domain.ErrNotFound
	}
	row, err := r.queries.GetMediaItemByFilePath(ctx, sql.NullString{String: filePath, Valid: true})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainMediaItem(row), nil
}

func (r *mediaItemRepository) GetByLibraryID(ctx context.Context, libraryID int64) ([]domain.MediaItem, error) {
	rows, err := r.queries.GetMediaItemsByLibraryID(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	return toDomainMediaItems(rows), nil
}

func (r *mediaItemRepository) GetByParentID(ctx context.Context, parentID int64) ([]domain.MediaItem, error) {
	rows, err := r.queries.GetMediaItemsByParentID(ctx, toNullInt64Ptr(&parentID))
	if err != nil {
		return nil, err
	}
	return toDomainMediaItems(rows), nil
}

func (r *mediaItemRepository) GetBySeriesID(ctx context.Context, seriesID int64) ([]domain.MediaItem, error) {
	rows, err := r.queries.GetMediaItemsBySeriesID(ctx, toNullInt64Ptr(&seriesID))
	if err != nil {
		return nil, err
	}
	return toDomainMediaItems(rows), nil
}

func (r *mediaItemRepository) FindSeason(ctx context.Context, seriesID int64, seasonNumber int) (*domain.MediaItem, error) {
	row, err := r.queries.FindSeason(ctx, FindSeasonParams{
		SeriesID:     sql.NullInt64{Int64: seriesID, Valid: true},
		SeasonNumber: sql.NullInt64{Int64: int64(seasonNumber), Valid: true},
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainMediaItem(row), nil
}

func (r *mediaItemRepository) FindSeriesByPath(ctx context.Context, libraryID int64, dirPath string) (*domain.MediaItem, error) {
	if dirPath == "" {
		return nil, domain.ErrNotFound
	}
	row, err := r.queries.FindSeriesByPath(ctx, FindSeriesByPathParams{
		LibraryID: libraryID,
		FilePath:  sql.NullString{String: dirPath, Valid: true},
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainMediaItem(row), nil
}

func (r *mediaItemRepository) QueryItems(ctx context.Context, filter repository.ItemFilter) ([]domain.MediaItem, int64, error) {
	if filter.EnforceLibraryACL && len(filter.LibraryIDs) == 0 {
		return []domain.MediaItem{}, 0, nil
	}

	var conditions []string
	var whereArgs []any

	if len(filter.LibraryIDs) > 0 {
		ph := placeholders(len(filter.LibraryIDs))
		conditions = append(conditions, fmt.Sprintf("m.library_id IN (%s)", ph))
		for _, id := range filter.LibraryIDs {
			whereArgs = append(whereArgs, id)
		}
	}

	if filter.LibraryID != nil {
		conditions = append(conditions, "m.library_id = ?")
		whereArgs = append(whereArgs, *filter.LibraryID)
	}

	if filter.ParentID != nil {
		conditions = append(conditions, "m.parent_id = ?")
		whereArgs = append(whereArgs, *filter.ParentID)
	}

	if filter.SeriesID != nil {
		conditions = append(conditions, "m.series_id = ?")
		whereArgs = append(whereArgs, *filter.SeriesID)
	}

	if len(filter.MediaTypes) > 0 {
		ph := placeholders(len(filter.MediaTypes))
		conditions = append(conditions, fmt.Sprintf("m.media_type IN (%s)", ph))
		for _, mt := range filter.MediaTypes {
			whereArgs = append(whereArgs, mt)
		}
	}

	if len(filter.Genres) > 0 {
		ph := placeholders(len(filter.Genres))
		conditions = append(conditions, fmt.Sprintf("EXISTS (SELECT 1 FROM json_each(m.genres_json) je WHERE lower(je.value) IN (%s))", ph))
		for _, g := range filter.Genres {
			whereArgs = append(whereArgs, strings.ToLower(strings.TrimSpace(g)))
		}
	}

	if term := strings.TrimSpace(filter.SearchTerm); term != "" {
		pattern := "%" + term + "%"
		conditions = append(conditions, "(lower(m.title) LIKE lower(?) OR lower(COALESCE(m.original_title, '')) LIKE lower(?))")
		whereArgs = append(whereArgs, pattern, pattern)
	}

	if filter.IsPlayed != nil {
		if *filter.IsPlayed {
			conditions = append(conditions, "COALESCE(ums.played, 0) = 1")
		} else {
			conditions = append(conditions, "COALESCE(ums.played, 0) = 0")
		}
	}

	if filter.IsFavorite != nil {
		if *filter.IsFavorite {
			conditions = append(conditions, "COALESCE(ums.is_favorite, 0) = 1")
		} else {
			conditions = append(conditions, "COALESCE(ums.is_favorite, 0) = 0")
		}
	}

	if filter.IsResume != nil {
		if *filter.IsResume {
			conditions = append(conditions, "COALESCE(ums.position_ticks, 0) > 0 AND COALESCE(ums.played, 0) = 0")
		} else {
			conditions = append(conditions, "(COALESCE(ums.position_ticks, 0) = 0 OR COALESCE(ums.played, 0) = 1)")
		}
	}

	if !filter.Recursive &&
		filter.ParentID == nil &&
		filter.SeriesID == nil &&
		len(filter.MediaTypes) == 0 &&
		strings.TrimSpace(filter.SearchTerm) == "" &&
		len(filter.Genres) == 0 &&
		filter.IsPlayed == nil &&
		filter.IsFavorite == nil &&
		filter.IsResume == nil {
		conditions = append(conditions, "m.parent_id IS NULL")
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := fmt.Sprintf(`
		SELECT count(*)
		FROM media_items m
		LEFT JOIN user_media_state ums ON ums.item_id = m.id AND ums.user_id = ?
		%s
	`, whereClause)

	countArgs := make([]any, 0, 1+len(whereArgs))
	countArgs = append(countArgs, filter.UserID)
	countArgs = append(countArgs, whereArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	if total == 0 {
		return []domain.MediaItem{}, 0, nil
	}

	orderDir := "ASC"
	if strings.EqualFold(filter.SortOrder, "desc") {
		orderDir = "DESC"
	}

	var orderBy string
	switch strings.ToLower(strings.TrimSpace(filter.SortBy)) {
	case "date_added":
		orderBy = fmt.Sprintf("m.added_at %s, m.id %s", orderDir, orderDir)
	case "release_date":
		orderBy = fmt.Sprintf("COALESCE(m.premiere_date, '') %s, COALESCE(m.year, 0) %s, m.sort_title ASC", orderDir, orderDir)
	case "rating":
		orderBy = fmt.Sprintf("COALESCE(m.community_rating, 0) %s, m.sort_title ASC", orderDir)
	case "random":
		orderBy = "RANDOM()"
	case "episode":
		orderBy = fmt.Sprintf("COALESCE(m.season_number, 0) %s, COALESCE(m.episode_number, 0) %s, m.sort_title ASC", orderDir, orderDir)
	default:
		if filter.IsResume != nil && *filter.IsResume && filter.SortBy == "" {
			orderBy = "COALESCE(ums.last_played_at, m.added_at) DESC, m.id DESC"
		} else {
			orderBy = fmt.Sprintf("m.sort_title %s, m.id ASC", orderDir)
		}
	}

	dataQuery := fmt.Sprintf(`
		SELECT
			m.id, m.uuid, m.library_id, m.parent_id, m.series_id, m.media_type,
			m.title, m.original_title, m.sort_title, m.overview, m.tagline,
			m.year, m.premiere_date, m.official_rating, m.community_rating, m.runtime_ticks,
			m.season_number, m.episode_number, m.file_path, m.file_size, m.container,
			m.video_codec, m.audio_codec, m.width, m.height, m.bitrate,
			m.genres_json, m.studios_json, m.people_json,
			m.tmdb_id, m.imdb_id, m.tvdb_id, m.added_at, m.updated_at,
			COALESCE(ser.title, '') AS series_name,
			COALESCE(ser.uuid, '') AS series_uuid,
			COALESCE(sea.uuid, '') AS season_uuid,
			ums.user_id, ums.position_ticks, ums.played, ums.play_count, ums.is_favorite, ums.last_played_at
		FROM media_items m
		LEFT JOIN media_items ser ON ser.id = m.series_id
		LEFT JOIN media_items sea ON sea.id = m.parent_id AND m.media_type = 'episode'
		LEFT JOIN user_media_state ums ON ums.item_id = m.id AND ums.user_id = ?
		%s
		ORDER BY %s
	`, whereClause, orderBy)

	dataArgs := make([]any, 0, 1+len(whereArgs)+2)
	dataArgs = append(dataArgs, filter.UserID)
	dataArgs = append(dataArgs, whereArgs...)

	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if filter.Limit > 0 {
		dataQuery += " LIMIT ? OFFSET ?"
		dataArgs = append(dataArgs, filter.Limit, offset)
	} else if offset > 0 {
		dataQuery += " LIMIT -1 OFFSET ?"
		dataArgs = append(dataArgs, offset)
	}

	rows, err := r.db.QueryContext(ctx, dataQuery, dataArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]domain.MediaItem, 0)
	for rows.Next() {
		item, err := scanHydratedMediaItem(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, err
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	if err := r.attachArtwork(ctx, items); err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

func (r *mediaItemRepository) GetNextUp(ctx context.Context, userID int64, allowedLibraryIDs []int64, enforceACL bool, seriesID *int64, limit int) ([]domain.MediaItem, error) {
	if enforceACL && len(allowedLibraryIDs) == 0 {
		return []domain.MediaItem{}, nil
	}
	if limit <= 0 {
		limit = 20
	}

	var seriesIDs []int64
	if seriesID != nil {
		seriesIDs = []int64{*seriesID}
	} else {
		var args []any
		args = append(args, userID)
		aclClause := ""
		if len(allowedLibraryIDs) > 0 {
			aclClause = fmt.Sprintf("AND e.library_id IN (%s)", placeholders(len(allowedLibraryIDs)))
			for _, id := range allowedLibraryIDs {
				args = append(args, id)
			}
		}

		q := fmt.Sprintf(`
			SELECT e.series_id
			FROM user_media_state ums
			INNER JOIN media_items e ON e.id = ums.item_id
			WHERE ums.user_id = ?
			  AND e.media_type = 'episode'
			  AND e.series_id IS NOT NULL
			  AND (ums.played = 1 OR ums.position_ticks > 0)
			  %s
			GROUP BY e.series_id
			ORDER BY COALESCE(MAX(ums.last_played_at), '') DESC, e.series_id DESC
		`, aclClause)

		rows, err := r.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sid int64
			if err := rows.Scan(&sid); err != nil {
				_ = rows.Close()
				return nil, err
			}
			seriesIDs = append(seriesIDs, sid)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if len(seriesIDs) == 0 {
		return []domain.MediaItem{}, nil
	}

	results := make([]domain.MediaItem, 0, min(limit, len(seriesIDs)))
	for _, sid := range seriesIDs {
		if len(results) >= limit {
			break
		}
		ep, err := r.nextUpForSeries(ctx, userID, sid, allowedLibraryIDs, enforceACL)
		if err != nil {
			return nil, err
		}
		if ep != nil {
			results = append(results, *ep)
		}
	}

	if err := r.attachArtwork(ctx, results); err != nil {
		return nil, err
	}

	return results, nil
}

func (r *mediaItemRepository) nextUpForSeries(ctx context.Context, userID, seriesID int64, allowedLibraryIDs []int64, enforceACL bool) (*domain.MediaItem, error) {
	// Find highest watched (season_number, episode_number) for this user & series.
	var maxSeason, maxEpisode int64
	hasWatched := false
	err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(e.season_number, 0), COALESCE(e.episode_number, 0)
		FROM user_media_state ums
		INNER JOIN media_items e ON e.id = ums.item_id
		WHERE ums.user_id = ?
		  AND e.series_id = ?
		  AND e.media_type = 'episode'
		  AND ums.played = 1
		ORDER BY COALESCE(e.season_number, 0) DESC, COALESCE(e.episode_number, 0) DESC
		LIMIT 1
	`, userID, seriesID).Scan(&maxSeason, &maxEpisode)
	if err == nil {
		hasWatched = true
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	var conds []string
	var args []any
	args = append(args, userID) // for LEFT JOIN user_media_state

	conds = append(conds, "m.series_id = ?")
	args = append(args, seriesID)
	conds = append(conds, "m.media_type = 'episode'")
	conds = append(conds, "COALESCE(ums.played, 0) = 0")

	if enforceACL || len(allowedLibraryIDs) > 0 {
		conds = append(conds, fmt.Sprintf("m.library_id IN (%s)", placeholders(len(allowedLibraryIDs))))
		for _, id := range allowedLibraryIDs {
			args = append(args, id)
		}
	}

	if hasWatched {
		conds = append(conds, "(COALESCE(m.season_number, 0) > ? OR (COALESCE(m.season_number, 0) = ? AND COALESCE(m.episode_number, 0) > ?))")
		args = append(args, maxSeason, maxSeason, maxEpisode)
	}

	q := fmt.Sprintf(`
		SELECT
			m.id, m.uuid, m.library_id, m.parent_id, m.series_id, m.media_type,
			m.title, m.original_title, m.sort_title, m.overview, m.tagline,
			m.year, m.premiere_date, m.official_rating, m.community_rating, m.runtime_ticks,
			m.season_number, m.episode_number, m.file_path, m.file_size, m.container,
			m.video_codec, m.audio_codec, m.width, m.height, m.bitrate,
			m.genres_json, m.studios_json, m.people_json,
			m.tmdb_id, m.imdb_id, m.tvdb_id, m.added_at, m.updated_at,
			COALESCE(ser.title, '') AS series_name,
			COALESCE(ser.uuid, '') AS series_uuid,
			COALESCE(sea.uuid, '') AS season_uuid,
			ums.user_id, ums.position_ticks, ums.played, ums.play_count, ums.is_favorite, ums.last_played_at
		FROM media_items m
		LEFT JOIN media_items ser ON ser.id = m.series_id
		LEFT JOIN media_items sea ON sea.id = m.parent_id AND m.media_type = 'episode'
		LEFT JOIN user_media_state ums ON ums.item_id = m.id AND ums.user_id = ?
		WHERE %s
		ORDER BY COALESCE(m.season_number, 0) ASC, COALESCE(m.episode_number, 0) ASC, m.id ASC
		LIMIT 1
	`, strings.Join(conds, " AND "))

	row := r.db.QueryRowContext(ctx, q, args...)
	item, err := scanHydratedMediaItem(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

func (r *mediaItemRepository) GetGenres(ctx context.Context, allowedLibraryIDs []int64, enforceACL bool, libraryID *int64) ([]string, error) {
	if enforceACL && len(allowedLibraryIDs) == 0 {
		return []string{}, nil
	}

	var conds []string
	var args []any
	conds = append(conds, "genres_json != '[]'", "genres_json != ''")

	if len(allowedLibraryIDs) > 0 {
		conds = append(conds, fmt.Sprintf("library_id IN (%s)", placeholders(len(allowedLibraryIDs))))
		for _, id := range allowedLibraryIDs {
			args = append(args, id)
		}
	}
	if libraryID != nil {
		conds = append(conds, "library_id = ?")
		args = append(args, *libraryID)
	}

	q := fmt.Sprintf("SELECT genres_json FROM media_items WHERE %s", strings.Join(conds, " AND "))
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seen := make(map[string]string)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var genres []string
		if err := json.Unmarshal([]byte(raw), &genres); err == nil {
			for _, g := range genres {
				g = strings.TrimSpace(g)
				if g == "" {
					continue
				}
				key := strings.ToLower(g)
				if _, exists := seen[key]; !exists {
					seen[key] = g
				}
			}
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	res := make([]string, 0, len(seen))
	for _, g := range seen {
		res = append(res, g)
	}
	sort.Slice(res, func(i, j int) bool {
		return strings.ToLower(res[i]) < strings.ToLower(res[j])
	})
	return res, nil
}

func (r *mediaItemRepository) hydrateRelations(ctx context.Context, item *domain.MediaItem) {
	if item == nil {
		return
	}
	if item.SeriesID != nil {
		if ser, err := r.queries.GetMediaItemByID(ctx, *item.SeriesID); err == nil {
			item.SeriesName = ser.Title
			item.SeriesUUID = ser.Uuid
		}
	}
	if item.MediaType == domain.MediaTypeEpisode && item.ParentID != nil {
		if sea, err := r.queries.GetMediaItemByID(ctx, *item.ParentID); err == nil {
			item.SeasonUUID = sea.Uuid
		}
	}
}

func (r *mediaItemRepository) attachArtwork(ctx context.Context, items []domain.MediaItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	rows, err := r.queries.GetArtworkByItemIDs(ctx, ids)
	if err != nil {
		return err
	}
	byItem := make(map[int64][]domain.Artwork)
	for _, row := range rows {
		byItem[row.ItemID] = append(byItem[row.ItemID], *toDomainArtwork(row))
	}
	for i := range items {
		if arts, ok := byItem[items[i].ID]; ok {
			items[i].Artwork = arts
		}
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanHydratedMediaItem(s rowScanner) (*domain.MediaItem, error) {
	var row MediaItem
	var seriesName, seriesUUID, seasonUUID string
	var stateUserID, statePosTicks, statePlayed, statePlayCount, stateFav sql.NullInt64
	var stateLastPlayed sql.NullTime

	err := s.Scan(
		&row.ID, &row.Uuid, &row.LibraryID, &row.ParentID, &row.SeriesID, &row.MediaType,
		&row.Title, &row.OriginalTitle, &row.SortTitle, &row.Overview, &row.Tagline,
		&row.Year, &row.PremiereDate, &row.OfficialRating, &row.CommunityRating, &row.RuntimeTicks,
		&row.SeasonNumber, &row.EpisodeNumber, &row.FilePath, &row.FileSize, &row.Container,
		&row.VideoCodec, &row.AudioCodec, &row.Width, &row.Height, &row.Bitrate,
		&row.GenresJson, &row.StudiosJson, &row.PeopleJson,
		&row.TmdbID, &row.ImdbID, &row.TvdbID, &row.AddedAt, &row.UpdatedAt,
		&seriesName, &seriesUUID, &seasonUUID,
		&stateUserID, &statePosTicks, &statePlayed, &statePlayCount, &stateFav, &stateLastPlayed,
	)
	if err != nil {
		return nil, err
	}

	item := toDomainMediaItem(row)
	item.SeriesName = seriesName
	item.SeriesUUID = seriesUUID
	item.SeasonUUID = seasonUUID
	if stateUserID.Valid {
		item.UserState = &domain.UserMediaState{
			UserID:        stateUserID.Int64,
			ItemID:        row.ID,
			PositionTicks: statePosTicks.Int64,
			Played:        statePlayed.Int64 != 0,
			PlayCount:     int(statePlayCount.Int64),
			IsFavorite:    stateFav.Int64 != 0,
			LastPlayedAt:  fromNullTimePtr(stateLastPlayed),
		}
	}
	return item, nil
}

func marshalMediaMetadata(item *domain.MediaItem) (string, string, string, error) {
	genres := item.Genres
	if genres == nil {
		genres = []string{}
	}
	genresB, err := json.Marshal(genres)
	if err != nil {
		return "", "", "", err
	}

	studios := item.Studios
	if studios == nil {
		studios = []string{}
	}
	studiosB, err := json.Marshal(studios)
	if err != nil {
		return "", "", "", err
	}

	people := item.People
	if people == nil {
		people = []domain.Person{}
	}
	peopleB, err := json.Marshal(people)
	if err != nil {
		return "", "", "", err
	}
	return string(genresB), string(studiosB), string(peopleB), nil
}

func toDomainMediaItem(row MediaItem) *domain.MediaItem {
	var genres []string
	if row.GenresJson != "" {
		_ = json.Unmarshal([]byte(row.GenresJson), &genres)
	}
	var studios []string
	if row.StudiosJson != "" {
		_ = json.Unmarshal([]byte(row.StudiosJson), &studios)
	}
	var people []domain.Person
	if row.PeopleJson != "" {
		_ = json.Unmarshal([]byte(row.PeopleJson), &people)
	}

	var year int
	if row.Year.Valid {
		year = int(row.Year.Int64)
	}
	var communityRating float64
	if row.CommunityRating.Valid {
		communityRating = row.CommunityRating.Float64
	}
	var seasonNum, episodeNum int
	if row.SeasonNumber.Valid {
		seasonNum = int(row.SeasonNumber.Int64)
	}
	if row.EpisodeNumber.Valid {
		episodeNum = int(row.EpisodeNumber.Int64)
	}

	return &domain.MediaItem{
		ID:              row.ID,
		UUID:            row.Uuid,
		LibraryID:       row.LibraryID,
		ParentID:        fromNullInt64Ptr(row.ParentID),
		SeriesID:        fromNullInt64Ptr(row.SeriesID),
		MediaType:       row.MediaType,
		Title:           row.Title,
		OriginalTitle:   fromNullString(row.OriginalTitle),
		SortTitle:       row.SortTitle,
		Overview:        fromNullString(row.Overview),
		Tagline:         fromNullString(row.Tagline),
		Year:            year,
		PremiereDate:    fromNullString(row.PremiereDate),
		OfficialRating:  fromNullString(row.OfficialRating),
		CommunityRating: communityRating,
		RuntimeTicks:    row.RuntimeTicks,
		SeasonNumber:    seasonNum,
		EpisodeNumber:   episodeNum,
		FilePath:        fromNullString(row.FilePath),
		FileSize:        row.FileSize,
		Container:       fromNullString(row.Container),
		VideoCodec:      fromNullString(row.VideoCodec),
		AudioCodec:      fromNullString(row.AudioCodec),
		Width:           int(row.Width),
		Height:          int(row.Height),
		Bitrate:         row.Bitrate,
		Genres:          genres,
		Studios:         studios,
		People:          people,
		TMDBID:          fromNullInt64Ptr(row.TmdbID),
		IMDBID:          fromNullString(row.ImdbID),
		TVDBID:          fromNullInt64Ptr(row.TvdbID),
		AddedAt:         row.AddedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func toDomainMediaItems(rows []MediaItem) []domain.MediaItem {
	res := make([]domain.MediaItem, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainMediaItem(row))
	}
	return res
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(n*2 - 1)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('?')
	}
	return b.String()
}
