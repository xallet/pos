-- Enable extensions for UUIDs and geospatial distance via earthdistance.
create extension if not exists "uuid-ossp";
create extension if not exists "cube";
create extension if not exists "earthdistance";

-- Users authenticated in the app.
create table if not exists app_users (
  id uuid primary key default uuid_generate_v4(),
  username text not null unique,
  password_hash text,
  created_at timestamptz not null default now()
);

-- Short-lived codes issued to link Telegram/WhatsApp accounts.
create table if not exists link_codes (
  code text primary key,
  user_id uuid not null references app_users(id) on delete cascade,
  status text not null default 'pending' check (status in ('pending', 'verified')),
  expires_at timestamptz default now() + interval '15 minutes',
  created_at timestamptz not null default now()
);

-- Provider identifiers tied to a user (e.g., telegram:@handle, whatsapp:+234...).
create table if not exists provider_identifiers (
  id uuid primary key default uuid_generate_v4(),
  user_id uuid not null references app_users(id) on delete cascade,
  provider text not null check (provider in ('telegram', 'whatsapp')),
  identifier text not null,
  linked_at timestamptz not null default now(),
  unique (provider, identifier)
);

-- Collectible assets.
create table if not exists assets (
  id uuid primary key default uuid_generate_v4(),
  name text not null,
  description text,
  created_at timestamptz not null default now()
);

-- Asset coordinates; an asset can appear in many spots.
create table if not exists asset_locations (
  asset_id uuid not null references assets(id) on delete cascade,
  lat double precision not null,
  lng double precision not null,
  radius_meters integer not null default 250,
  primary key (asset_id, lat, lng)
);

create index if not exists idx_asset_locations_earth on asset_locations using gist (ll_to_earth(lat, lng));

-- Helper to fetch nearby assets by radius (meters).
create or replace function nearby_assets(q_lat double precision, q_lng double precision, q_radius integer default 250)
returns table (
  asset_id uuid,
  name text,
  description text,
  lat double precision,
  lng double precision,
  radius_meters integer
) as $$
  select a.id,
         a.name,
         a.description,
         al.lat,
         al.lng,
         coalesce(al.radius_meters, q_radius)
  from asset_locations al
  join assets a on a.id = al.asset_id
  where earth_distance(
          ll_to_earth(q_lat, q_lng),
          ll_to_earth(al.lat, al.lng)
        ) <= coalesce(al.radius_meters, q_radius);
$$ language sql stable;
