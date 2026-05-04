-- Cached Open Library book metadata. Shared across the user's lists.
CREATE TABLE books (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    external_id     TEXT    NOT NULL UNIQUE,                  -- OL works key, e.g. /works/OL21745884W
    book_id         TEXT    UNIQUE,                           -- OL cover_edition_key (optional)
    title           TEXT    NOT NULL,
    authors         TEXT,                                     -- comma-joined
    published_year  INTEGER,
    page_count      INTEGER,
    description     TEXT,
    cover_id        TEXT,
    raw_data        TEXT,                                     -- raw works JSON
    cached_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- A book's place in the user's library. Single-user app: at most one row per book.
CREATE TABLE user_books (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id         INTEGER NOT NULL UNIQUE REFERENCES books(id) ON DELETE CASCADE,
    list            TEXT    NOT NULL CHECK (list IN ('want_to_read','currently_reading','read')),
    current_page    INTEGER NOT NULL DEFAULT 0 CHECK (current_page >= 0),
    started_at      TIMESTAMP,
    finished_at     TIMESTAMP,
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX user_books_list_idx ON user_books(list);

CREATE TABLE book_notes (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_book_id    INTEGER NOT NULL REFERENCES user_books(id) ON DELETE CASCADE,
    page            INTEGER NOT NULL CHECK (page >= 0),
    note            TEXT    NOT NULL CHECK (length(note) > 0 AND length(note) <= 250),
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX book_notes_user_book_id_idx ON book_notes(user_book_id);

-- Rule: a user_book in 'read' is immutable.
CREATE TRIGGER user_books_read_no_update
BEFORE UPDATE ON user_books
FOR EACH ROW
WHEN OLD.list = 'read'
BEGIN
    SELECT RAISE(ABORT, 'user_book is in read list and is immutable');
END;

CREATE TRIGGER user_books_read_no_delete
BEFORE DELETE ON user_books
FOR EACH ROW
WHEN OLD.list = 'read'
BEGIN
    SELECT RAISE(ABORT, 'user_book is in read list and cannot be deleted');
END;

-- Rule: notes can only be added while the parent user_book is currently_reading.
CREATE TRIGGER book_notes_only_while_reading
BEFORE INSERT ON book_notes
FOR EACH ROW
WHEN (SELECT list FROM user_books WHERE id = NEW.user_book_id) <> 'currently_reading'
BEGIN
    SELECT RAISE(ABORT, 'notes can only be added while book is currently_reading');
END;
