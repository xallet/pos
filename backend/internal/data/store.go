package data

import (
	"context"
	"errors"
	"fmt"
	"math/rand"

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
