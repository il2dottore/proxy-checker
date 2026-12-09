-- +goose Up
-- Service catalogue: one row per site a proxy is probed against.
CREATE TABLE service_target (
    code         text PRIMARY KEY,
    display_name text    NOT NULL,
    probe_url    text    NOT NULL,
    marker       text    NOT NULL,
    enabled      boolean NOT NULL DEFAULT true,
    sort         integer NOT NULL
);

INSERT INTO service_target (code, display_name, probe_url, marker, sort) VALUES
    ('facebook',  'Facebook',  'https://www.facebook.com/lite/',         'facebook.com/lite', 1),
    ('google',    'Google',    'https://www.google.com/',                '<title>Google</title>', 2),
    ('instagram', 'Instagram', 'https://www.instagram.com/',             'cdninstagram', 3),
    ('pinterest', 'Pinterest', 'https://www.pinterest.com/manifest.json', 'com.pinterest', 4),
    ('spotify',   'Spotify',   'https://open.spotify.com/',              '<title>Spotify', 5),
    ('tiktok',    'TikTok',    'https://www.tiktok.com/explore',         '__UNIVERSAL_DATA_FOR_REHYDRATION__', 6),
    ('twitch',    'Twitch',    'https://www.twitch.tv/',                 '<title>Twitch</title>', 7),
    ('vk',        'VK',        'https://id.vk.com/about/id',             'VK ID', 8),
    ('x',         'X',         'https://x.com/',                         'X (formerly Twitter)', 9),
    ('yandex',    'Yandex',    'https://ya.ru/',                         '<title>Яндекс', 10),
    ('youtube',   'YouTube',   'https://www.youtube.com/',               'ytcfg.set', 11);

-- +goose Down
DROP TABLE service_target;
