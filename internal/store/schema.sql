CREATE TABLE guild_settings (
    guild_id TEXT NOT NULL PRIMARY KEY,
    time_zone TEXT NOT NULL CHECK (trim(time_zone) <> ''),
    require_signatures INTEGER NOT NULL DEFAULT 0 CHECK (require_signatures IN (0, 1))
);

CREATE TABLE players (
    guild_id TEXT NOT NULL REFERENCES guild_settings (guild_id),
    roster_id TEXT NOT NULL,
    name TEXT NOT NULL,
    skill INTEGER CHECK (skill IS NULL OR (typeof(skill) = 'integer' AND skill BETWEEN 0 AND 99)),
    discord_user_id TEXT,
    legacy_player_id TEXT,
    guest_confirmed_at INTEGER CHECK (typeof(guest_confirmed_at) IN ('null', 'integer')),
    archived_at INTEGER CHECK (typeof(archived_at) IN ('null', 'integer')),
    PRIMARY KEY (guild_id, roster_id),
    UNIQUE (guild_id, discord_user_id),
    UNIQUE (guild_id, legacy_player_id)
);

CREATE TABLE playing_sessions (
    guild_id TEXT NOT NULL REFERENCES guild_settings (guild_id),
    discord_event_id TEXT NOT NULL,
    PRIMARY KEY (guild_id, discord_event_id)
);

CREATE TABLE attendance (
    guild_id TEXT NOT NULL,
    discord_event_id TEXT NOT NULL,
    roster_id TEXT NOT NULL,
    PRIMARY KEY (guild_id, discord_event_id, roster_id),
    FOREIGN KEY (guild_id, discord_event_id) REFERENCES playing_sessions (guild_id, discord_event_id),
    FOREIGN KEY (guild_id, roster_id) REFERENCES players (guild_id, roster_id)
);

CREATE TABLE waivers (
    guild_id TEXT NOT NULL,
    roster_id TEXT NOT NULL,
    signed_at INTEGER NOT NULL CHECK (typeof(signed_at) = 'integer' AND signed_at >= 0),
    PRIMARY KEY (guild_id, roster_id, signed_at),
    FOREIGN KEY (guild_id, roster_id) REFERENCES players (guild_id, roster_id)
);

CREATE TABLE waiver_overrides (
    guild_id TEXT NOT NULL,
    discord_event_id TEXT NOT NULL,
    roster_id TEXT NOT NULL,
    organizer_discord_id TEXT NOT NULL CHECK (trim(organizer_discord_id) <> ''),
    authorized_at INTEGER NOT NULL CHECK (typeof(authorized_at) = 'integer'),
    reason TEXT NOT NULL CHECK (trim(reason, char(9, 10, 11, 12, 13, 32)) <> ''),
    PRIMARY KEY (guild_id, discord_event_id, roster_id),
    FOREIGN KEY (guild_id, discord_event_id) REFERENCES playing_sessions (guild_id, discord_event_id),
    FOREIGN KEY (guild_id, roster_id) REFERENCES players (guild_id, roster_id)
);

CREATE VIEW player_signatures AS
SELECT p.guild_id, p.roster_id, MAX (w.signed_at) AS signed_at
FROM players AS p
LEFT OUTER JOIN waivers AS w ON w.guild_id = p.guild_id AND w.roster_id = p.roster_id
GROUP BY p.guild_id, p.roster_id;
