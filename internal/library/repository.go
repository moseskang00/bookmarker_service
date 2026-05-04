package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrImmutable = errors.New("user_book is in read list and is immutable")
	ErrNotReading = errors.New("notes can only be added while book is currently_reading")
	ErrConflict  = errors.New("conflict")
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// UpsertBook inserts the book if it's new, otherwise refreshes mutable fields and returns the existing row.
func (r *Repository) UpsertBook(ctx context.Context, b *Book) (*Book, error) {
	existing, err := r.GetBookByExternalID(ctx, b.ExternalID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	const q = `
		INSERT INTO books (external_id, book_id, title, authors, published_year, page_count,
		                   description, cover_id, raw_data, cached_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)
		RETURNING id, created_at, updated_at`
	var bookKey sql.NullString
	if b.BookKey != "" {
		bookKey = sql.NullString{String: b.BookKey, Valid: true}
	}
	var raw sql.NullString
	if len(b.RawData) > 0 {
		raw = sql.NullString{String: string(b.RawData), Valid: true}
	}
	if err := r.db.QueryRowContext(ctx, q,
		b.ExternalID, bookKey, b.Title, b.Authors, b.PublishedYear, b.PageCount,
		b.Description, b.CoverID, raw, b.CachedAt,
	).Scan(&b.ID, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return nil, fmt.Errorf("insert book: %w", err)
	}
	return b, nil
}

// RefreshBook updates the mutable cached fields on an existing row and bumps cached_at.
func (r *Repository) RefreshBook(ctx context.Context, b *Book) error {
	const q = `
		UPDATE books
		   SET book_id = ?, title = ?, authors = ?, published_year = ?, page_count = ?,
		       description = ?, cover_id = ?, raw_data = ?, cached_at = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?
		 RETURNING updated_at`
	var bookKey sql.NullString
	if b.BookKey != "" {
		bookKey = sql.NullString{String: b.BookKey, Valid: true}
	}
	var raw sql.NullString
	if len(b.RawData) > 0 {
		raw = sql.NullString{String: string(b.RawData), Valid: true}
	}
	b.CachedAt = time.Now()
	if err := r.db.QueryRowContext(ctx, q,
		bookKey, b.Title, b.Authors, b.PublishedYear, b.PageCount,
		b.Description, b.CoverID, raw, b.CachedAt, b.ID,
	).Scan(&b.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("refresh book: %w", err)
	}
	return nil
}

func (r *Repository) GetBook(ctx context.Context, id int64) (*Book, error) {
	return r.scanBook(r.db.QueryRowContext(ctx, bookSelect+` WHERE id = ?`, id))
}

func (r *Repository) GetBookByExternalID(ctx context.Context, externalID string) (*Book, error) {
	return r.scanBook(r.db.QueryRowContext(ctx, bookSelect+` WHERE external_id = ?`, externalID))
}

const bookSelect = `
	SELECT id, external_id, COALESCE(book_id,''), title, COALESCE(authors,''),
	       published_year, page_count, COALESCE(description,''), COALESCE(cover_id,''),
	       COALESCE(raw_data,''), cached_at, created_at, updated_at
	FROM books`

type rowScanner interface {
	Scan(dest ...any) error
}

func (r *Repository) scanBook(row rowScanner) (*Book, error) {
	var b Book
	var raw string
	if err := row.Scan(&b.ID, &b.ExternalID, &b.BookKey, &b.Title, &b.Authors,
		&b.PublishedYear, &b.PageCount, &b.Description, &b.CoverID,
		&raw, &b.CachedAt, &b.CreatedAt, &b.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if raw != "" {
		b.RawData = []byte(raw)
	}
	return &b, nil
}

// AddToList creates a user_book row pointing at an already-cached book.
func (r *Repository) AddToList(ctx context.Context, bookID int64, list List) (*UserBook, error) {
	now := time.Now()
	ub := &UserBook{BookID: bookID, List: list}
	switch list {
	case CurrentlyReading:
		ub.StartedAt = &now
	case Read:
		ub.StartedAt = &now
		ub.FinishedAt = &now
	}
	const q = `
		INSERT INTO user_books (book_id, list, current_page, started_at, finished_at)
		VALUES (?,?,?,?,?)
		RETURNING id, created_at, updated_at`
	if err := r.db.QueryRowContext(ctx, q,
		ub.BookID, ub.List, ub.CurrentPage, ub.StartedAt, ub.FinishedAt,
	).Scan(&ub.ID, &ub.CreatedAt, &ub.UpdatedAt); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("%w: book is already in the library", ErrConflict)
		}
		return nil, fmt.Errorf("insert user_book: %w", err)
	}
	return ub, nil
}

func (r *Repository) GetUserBook(ctx context.Context, id int64) (*UserBook, error) {
	const q = userBookSelect + ` WHERE ub.id = ?`
	return r.scanUserBook(r.db.QueryRowContext(ctx, q, id))
}

func (r *Repository) ListUserBooks(ctx context.Context, list *List) ([]UserBook, error) {
	q := userBookSelect
	args := []any{}
	if list != nil {
		q += ` WHERE ub.list = ?`
		args = append(args, *list)
	}
	q += ` ORDER BY ub.created_at DESC`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserBook{}
	for rows.Next() {
		ub, err := r.scanUserBook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *ub)
	}
	return out, rows.Err()
}

const userBookSelect = `
	SELECT ub.id, ub.book_id, ub.list, ub.current_page, ub.started_at, ub.finished_at,
	       ub.created_at, ub.updated_at,
	       b.id, b.external_id, COALESCE(b.book_id,''), b.title, COALESCE(b.authors,''),
	       b.published_year, b.page_count, COALESCE(b.description,''), COALESCE(b.cover_id,''),
	       b.cached_at, b.created_at, b.updated_at
	FROM user_books ub
	JOIN books b ON b.id = ub.book_id`

func (r *Repository) scanUserBook(row rowScanner) (*UserBook, error) {
	var ub UserBook
	var b Book
	if err := row.Scan(
		&ub.ID, &ub.BookID, &ub.List, &ub.CurrentPage, &ub.StartedAt, &ub.FinishedAt,
		&ub.CreatedAt, &ub.UpdatedAt,
		&b.ID, &b.ExternalID, &b.BookKey, &b.Title, &b.Authors,
		&b.PublishedYear, &b.PageCount, &b.Description, &b.CoverID,
		&b.CachedAt, &b.CreatedAt, &b.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	ub.Book = &b
	return &ub, nil
}

// UpdateUserBook applies list/current_page changes. Stamps started_at/finished_at on transitions.
// The DB trigger blocks any update where the existing row is already 'read'.
func (r *Repository) UpdateUserBook(ctx context.Context, id int64, newList *List, newPage *int) (*UserBook, error) {
	current, err := r.GetUserBook(ctx, id)
	if err != nil {
		return nil, err
	}

	target := current.List
	if newList != nil {
		target = *newList
	}
	page := current.CurrentPage
	if newPage != nil {
		page = *newPage
	}

	startedAt := current.StartedAt
	finishedAt := current.FinishedAt
	now := time.Now()
	if target == CurrentlyReading && startedAt == nil {
		startedAt = &now
	}
	if target == Read && finishedAt == nil {
		finishedAt = &now
		if startedAt == nil {
			startedAt = &now
		}
	}

	const q = `
		UPDATE user_books
		   SET list = ?, current_page = ?, started_at = ?, finished_at = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`
	if _, err := r.db.ExecContext(ctx, q, target, page, startedAt, finishedAt, id); err != nil {
		return nil, mapTriggerError(err)
	}
	return r.GetUserBook(ctx, id)
}

func (r *Repository) DeleteUserBook(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM user_books WHERE id = ?`, id)
	if err != nil {
		return mapTriggerError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) AddNote(ctx context.Context, n *Note) error {
	const q = `INSERT INTO book_notes (user_book_id, page, note) VALUES (?,?,?) RETURNING id, created_at`
	if err := r.db.QueryRowContext(ctx, q, n.UserBookID, n.Page, n.Note).Scan(&n.ID, &n.CreatedAt); err != nil {
		return mapTriggerError(err)
	}
	return nil
}

func (r *Repository) ListNotes(ctx context.Context, userBookID int64) ([]Note, error) {
	const q = `SELECT id, user_book_id, page, note, created_at
	             FROM book_notes WHERE user_book_id = ?
	             ORDER BY page ASC, created_at ASC`
	rows, err := r.db.QueryContext(ctx, q, userBookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.ID, &n.UserBookID, &n.Page, &n.Note, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func mapTriggerError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "is in read list"):
		return fmt.Errorf("%w: %s", ErrImmutable, msg)
	case strings.Contains(msg, "notes can only be added while book is currently_reading"):
		return fmt.Errorf("%w: %s", ErrNotReading, msg)
	}
	return err
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
