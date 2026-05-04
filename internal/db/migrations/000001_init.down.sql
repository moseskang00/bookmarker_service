DROP TRIGGER IF EXISTS book_notes_only_while_reading;
DROP TRIGGER IF EXISTS user_books_read_no_delete;
DROP TRIGGER IF EXISTS user_books_read_no_update;
DROP INDEX IF EXISTS book_notes_user_book_id_idx;
DROP TABLE IF EXISTS book_notes;
DROP INDEX IF EXISTS user_books_list_idx;
DROP TABLE IF EXISTS user_books;
DROP TABLE IF EXISTS books;
