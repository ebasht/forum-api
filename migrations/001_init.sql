CREATE TABLE IF NOT EXISTS users (
  id BIGSERIAL PRIMARY KEY,
  first_name TEXT NOT NULL,
  last_name TEXT NOT NULL,
  display_name TEXT NOT NULL,
  name_norm TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT 'student',
  avatar_data BYTEA,
  avatar_mime TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT users_role_chk CHECK (role IN ('student', 'head', 'teacher', 'admin'))
);

CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions(user_id);

CREATE TABLE IF NOT EXISTS categories (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  ico TEXT NOT NULL,
  description TEXT NOT NULL,
  sort_order INT NOT NULL
);

CREATE TABLE IF NOT EXISTS threads (
  id BIGSERIAL PRIMARY KEY,
  category_id TEXT NOT NULL REFERENCES categories(id),
  tag TEXT NOT NULL,
  title TEXT NOT NULL,
  author_id BIGINT NOT NULL REFERENCES users(id),
  pinned BOOLEAN NOT NULL DEFAULT false,
  closed BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS threads_category_id_idx ON threads(category_id);
CREATE INDEX IF NOT EXISTS threads_author_id_idx ON threads(author_id);

CREATE TABLE IF NOT EXISTS posts (
  id BIGSERIAL PRIMARY KEY,
  thread_id BIGINT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
  author_id BIGINT NOT NULL REFERENCES users(id),
  body TEXT NOT NULL,
  edited BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS posts_thread_id_idx ON posts(thread_id);
CREATE INDEX IF NOT EXISTS posts_author_id_idx ON posts(author_id);

CREATE TABLE IF NOT EXISTS likes (
  post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (post_id, user_id)
);

INSERT INTO categories (id, name, ico, description, sort_order) VALUES
  ('schedule',   'Расписание',     '🗓️', 'Уроки и кабинеты.', 1),
  ('changes',    'Замены',         '🔄', 'Переносы и отмены уроков.', 2),
  ('homework',   'Домашка',        '📚', 'Задания по предметам.', 3),
  ('chat',       'Обсуждения',     '💬', 'Просто поболтать.', 4),
  ('marks',      'Оценки',         '✏️', 'Контрольные и оценки.', 5),
  ('help',       'Помощь',         '🤝', 'Объяснить тему.', 6),
  ('news',       'Новости',        '📰', 'Официальные новости. Создавать темы может только админ.', 7),
  ('class_news', 'Новости класса', '📢', 'Закрытый раздел: только староста и классный руководитель.', 8)
ON CONFLICT (id) DO NOTHING;
