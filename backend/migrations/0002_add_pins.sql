-- +goose Up
CREATE TABLE IF NOT EXISTS pins (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID,
    lat DOUBLE PRECISION NOT NULL,
    lng DOUBLE PRECISION NOT NULL,
    status TEXT DEFAULT 'pending', -- 'pending', 'completed', 'expired'
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    expires_at TIMESTAMP WITH TIME ZONE DEFAULT NOW() + INTERVAL '24 hours',
    verified BOOLEAN DEFAULT FALSE,
    is_private BOOLEAN DEFAULT FALSE
);

CREATE TABLE IF NOT EXISTS pin_videos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pin_id UUID REFERENCES pins(id) ON DELETE CASCADE,
    video_url TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS pin_likes (
    user_id UUID NOT NULL, -- Will link to users table later
    video_id UUID REFERENCES pin_videos(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, video_id)
);

CREATE TABLE IF NOT EXISTS saved_pins (
    user_id UUID NOT NULL,
    pin_id UUID REFERENCES pins(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, pin_id)
);

CREATE INDEX idx_pins_location ON pins(lat, lng);
CREATE INDEX idx_pins_expires ON pins(expires_at) WHERE status = 'pending';
CREATE INDEX idx_pin_videos_pin_id ON pin_videos(pin_id);


-- +goose Down
DROP TABLE IF EXISTS pins;
