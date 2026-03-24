package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Coordinate struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

type Asset struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Coordinates []Coordinate `json:"coordinates,omitempty"`
}

type Store struct {
	db *pgxpool.Pool
}

func NewStore(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

type PinVideo struct {
	ID        string `json:"id"`
	PinID     string `json:"pin_id"`
	VideoURL  string `json:"video_url"`
	CreatedAt string `json:"created_at"`
}

type Pin struct {
	ID        string          `json:"id"`
	UserID    *string         `json:"user_id"`
	Type      string          `json:"type"` // location, bookmark, history, note, etc.
	Title     string          `json:"title,omitempty"`
	URL       string          `json:"url,omitempty"`
	Lat       *float64        `json:"lat,omitempty"`
	Lng       *float64        `json:"lng,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	Videos    []PinVideo      `json:"videos,omitempty"`
	Status    string          `json:"status"`
	CreatedAt string          `json:"created_at"`
	ExpiresAt string          `json:"expires_at"`
	Verified  bool            `json:"verified"`
	IsPrivate bool            `json:"is_private"`
}

func (s *Store) CreatePin(ctx context.Context, lat, lng float64, isPrivate bool) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `
		insert into pins (lat, lng, status, expires_at, is_private)
		values ($1, $2, 'pending', now() + interval '24 hours', $3)
		returning id
	`, lat, lng, isPrivate).Scan(&id)
	return id, err
}

func (s *Store) UpsertPin(ctx context.Context, p Pin) (string, error) {
	var id string
	metaJSON, _ := json.Marshal(p.Metadata)

	// If URL is provided, we might want to upsert to avoid duplicates for history/bookmarks
	if p.URL != "" {
		err := s.db.QueryRow(ctx, `
			insert into pins (user_id, type, title, url, lat, lng, metadata, is_private)
			values ($1, $2, $3, $4, $5, $6, $7, $8)
			on conflict (url) where url is not null
			do update set title = excluded.title, metadata = excluded.metadata, updated_at = now()
			returning id
		`, p.UserID, p.Type, p.Title, p.URL, p.Lat, p.Lng, metaJSON, p.IsPrivate).Scan(&id)
		return id, err
	}

	err := s.db.QueryRow(ctx, `
		insert into pins (user_id, type, title, lat, lng, metadata, is_private)
		values ($1, $2, $3, $4, $5, $6, $7)
		returning id
	`, p.UserID, p.Type, p.Title, p.Lat, p.Lng, metaJSON, p.IsPrivate).Scan(&id)
	return id, err
}

func (s *Store) AddPinVideo(ctx context.Context, pinID, videoURL string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// 1. Insert into pin_videos
	_, err = tx.Exec(ctx, `
		insert into pin_videos (pin_id, video_url)
		values ($1, $2)
	`, pinID, videoURL)
	if err != nil {
		return err
	}

	// 2. Update pin status to completed
	_, err = tx.Exec(ctx, `
		update pins 
		set status = 'completed'
		where id = $1 and (expires_at > now() or expires_at is null)
	`, pinID)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *Store) ListPendingPins(ctx context.Context) ([]Pin, error) {
	rows, err := s.db.Query(ctx, `
		select id, type, title, url, lat, lng, status, created_at, expires_at, verified, is_private
		from pins
		where status = 'pending' and expires_at > now()
		order by created_at desc
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pins []Pin
	for rows.Next() {
		var p Pin
		var cat, eat time.Time
		if err := rows.Scan(&p.ID, &p.Type, &p.Title, &p.URL, &p.Lat, &p.Lng, &p.Status, &cat, &eat, &p.Verified, &p.IsPrivate); err != nil {
			return nil, err
		}
		p.CreatedAt = cat.Format(time.RFC3339)
		p.ExpiresAt = eat.Format(time.RFC3339)
		pins = append(pins, p)
	}
	return pins, nil
}

func (s *Store) ListRecentPins(ctx context.Context, limit int, showPrivate bool) ([]Pin, error) {
	query := `
		select p.id, p.type, p.title, p.url, p.lat, p.lng, p.status, p.created_at, p.expires_at, p.verified, p.is_private, p.metadata,
		       coalesce(json_agg(json_build_object('id', pv.id, 'video_url', pv.video_url, 'created_at', pv.created_at)) filter (where pv.id is not null), '[]') as videos
		from pins p
		left join pin_videos pv on p.id = pv.pin_id
		where (p.status = 'completed' or p.expires_at > now() or p.expires_at is null)
	`
	if !showPrivate {
		query += " and p.is_private = false"
	}
	query += " group by p.id order by p.created_at desc limit $1"

	rows, err := s.db.Query(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pins []Pin
	for rows.Next() {
		var p Pin
		var cat, eat time.Time
		var videosJSON, metaJSON []byte
		if err := rows.Scan(&p.ID, &p.Type, &p.Title, &p.URL, &p.Lat, &p.Lng, &p.Status, &cat, &eat, &p.Verified, &p.IsPrivate, &metaJSON, &videosJSON); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(videosJSON, &p.Videos); err != nil {
			return nil, err
		}
		if metaJSON != nil {
			_ = json.Unmarshal(metaJSON, &p.Metadata)
		}
		p.CreatedAt = cat.Format(time.RFC3339)
		p.ExpiresAt = eat.Format(time.RFC3339)
		pins = append(pins, p)
	}
	return pins, nil
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.Ping(ctx)
}

func (s *Store) EnsureUser(ctx context.Context, username string) (string, bool, error) {
	var id string
	err := s.db.QueryRow(ctx, `select id from users where username=$1`, username).Scan(&id)
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	err = s.db.QueryRow(ctx, `insert into users (username) values ($1) returning id`, username).Scan(&id)
	if err != nil {
		return "", false, err
	}
	return id, true, err
}

func (s *Store) LookupUser(ctx context.Context, username string) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `select id from users where username=$1`, username).Scan(&id)
	return id, err
}

func (s *Store) LookupUsernameByID(ctx context.Context, userID string) (string, error) {
	var username string
	err := s.db.QueryRow(ctx, `select username from users where id=$1`, username).Scan(&username)
	return username, err
}

func (s *Store) IssueCode(ctx context.Context, userID string) (string, error) {
	const maxAttempts = 5
	for i := 0; i < maxAttempts; i++ {
		code := fmt.Sprintf("%06d", rand.Intn(1000000))
		_, err := s.db.Exec(ctx, `
			insert into link_codes (code, user_id, status, expires_at)
			values ($1, $2, 'pending', now() + interval '15 minutes')
		`, code, userID)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue
			}
			return "", err
		}
		return code, nil
	}
	return "", fmt.Errorf("could not generate unique code")
}

func (s *Store) VerifyCode(ctx context.Context, userID, code string) (bool, error) {
	var updated string
	err := s.db.QueryRow(ctx, `
		update link_codes
		set status='verified'
		where code=$1 and user_id=$2 and expires_at > now()
		returning code
	`, code, userID).Scan(&updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) ResolveCode(ctx context.Context, code string) (string, string, error) {
	var userID, status string
	err := s.db.QueryRow(ctx, `
		select user_id, status
		from link_codes
		where code=$1 and expires_at > now()
	`, code).Scan(&userID, &status)
	if err != nil {
		return "", "", err
	}
	return userID, status, nil
}

func (s *Store) LinkIdentifier(ctx context.Context, provider, handle, userID string) error {
	_, err := s.db.Exec(ctx, `
		insert into provider_identifiers (provider, driver, identifier, user_id, linked_at)
		values ($1, null, $2, $3, now())
		on conflict (provider, driver, identifier)
		do update set user_id=excluded.user_id, linked_at=now()
	`, provider, handle, userID)
	return err
}

func (s *Store) LinkIdentifierWithDriver(ctx context.Context, provider, driver, handle, userID string) error {
	_, err := s.db.Exec(ctx, `
		insert into provider_identifiers (provider, driver, identifier, user_id, linked_at)
		values ($1, $2, $3, $4, now())
		on conflict (provider, driver, identifier)
		do update set user_id=excluded.user_id, linked_at=now()
	`, provider, driver, handle, userID)
	return err
}

func (s *Store) LookupIdentifier(ctx context.Context, provider, handle string) (string, error) {
	var userID string
	err := s.db.QueryRow(ctx, `
		select user_id from provider_identifiers
		where provider=$1 and identifier=$2
	`, provider, handle).Scan(&userID)
	return userID, err
}

func (s *Store) LookupIdentifierWithDriver(ctx context.Context, provider, driver, handle string) (string, error) {
	var userID string
	err := s.db.QueryRow(ctx, `
		select user_id from provider_identifiers
		where provider=$1 and driver=$2 and identifier=$3
	`, provider, driver, handle).Scan(&userID)
	return userID, err
}

func (s *Store) CreateAsset(ctx context.Context, a Asset, defaultRadius float64) (Asset, error) {
	err := s.db.QueryRow(ctx, `
		insert into assets (name, description)
		values ($1, $2)
		returning id
	`, a.Name, a.Description).Scan(&a.ID)
	if err != nil {
		return a, err
	}
	for _, c := range a.Coordinates {
		_, err := s.db.Exec(ctx, `
			insert into asset_locations (asset_id, lat, lng, radius_meters)
			values ($1, $2, $3, $4)
		`, a.ID, c.Lat, c.Lng, int(defaultRadius))
		if err != nil {
			return a, err
		}
	}
	return a, nil
}

func (s *Store) ListNearby(ctx context.Context, lat, lng, radius float64) ([]Asset, error) {
	rows, err := s.db.Query(ctx, `
		select asset_id, name, description, lat, lng, radius_meters
		from nearby_assets($1, $2, $3)
	`, lat, lng, int(radius))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	assetsMap := make(map[string]Asset)
	coordsMap := make(map[string][]Coordinate)

	for rows.Next() {
		var (
			id          string
			name        string
			description *string
			clat        float64
			clng        float64
			_           int
		)
		if err := rows.Scan(&id, &name, &description, &clat, &clng, new(int)); err != nil {
			return nil, err
		}
		if _, ok := assetsMap[id]; !ok {
			assetsMap[id] = Asset{
				ID:          id,
				Name:        name,
				Description: coalesceString(description),
			}
		}
		coordsMap[id] = append(coordsMap[id], Coordinate{Lat: clat, Lng: clng})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var results []Asset
	for id, a := range assetsMap {
		a.Coordinates = coordsMap[id]
		results = append(results, a)
	}
	return results, nil
}

func coalesceString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
