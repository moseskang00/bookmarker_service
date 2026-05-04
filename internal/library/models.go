package library

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"bm_project/internal/openlibrary"
)

type List string

const (
	WantToRead       List = "want_to_read"
	CurrentlyReading List = "currently_reading"
	Read             List = "read"
)

func (l List) Valid() bool {
	switch l {
	case WantToRead, CurrentlyReading, Read:
		return true
	}
	return false
}

// Book is the cached Open Library metadata.
type Book struct {
	ID            int64           `json:"id"`
	ExternalID    string          `json:"external_id"`
	BookKey       string          `json:"book_key,omitempty"`
	Title         string          `json:"title"`
	Authors       string          `json:"authors,omitempty"`
	PublishedYear *int            `json:"published_year,omitempty"`
	PageCount     *int            `json:"page_count,omitempty"`
	Description   string          `json:"description,omitempty"`
	CoverID       string          `json:"cover_id,omitempty"`
	RawData       json.RawMessage `json:"-"`
	CachedAt      time.Time       `json:"cached_at"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// UserBook is a book's place in one of the three lists.
type UserBook struct {
	ID          int64      `json:"id"`
	BookID      int64      `json:"book_id"`
	List        List       `json:"list"`
	CurrentPage int        `json:"current_page"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Book        *Book      `json:"book,omitempty"`
}

type Note struct {
	ID         int64     `json:"id"`
	UserBookID int64     `json:"user_book_id"`
	Page       int       `json:"page"`
	Note       string    `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

// BookFromOpenLibrary builds a Book by merging a search entry with the works/books detail responses.
// The search entry supplies title/authors/year/cover; works supplies description; books supplies page count.
func BookFromOpenLibrary(entry openlibrary.SearchDoc, details *openlibrary.Details) (*Book, error) {
	b := &Book{CachedAt: time.Now()}

	key, ok := entry["key"].(string)
	if !ok || key == "" {
		return nil, fmt.Errorf("missing required field: key")
	}
	b.ExternalID = key

	if title, ok := entry["title"].(string); ok {
		b.Title = title
	} else {
		return nil, fmt.Errorf("missing required field: title")
	}
	if cek, ok := entry["cover_edition_key"].(string); ok {
		b.BookKey = cek
	}
	if cover, ok := entry["cover_i"].(float64); ok {
		b.CoverID = fmt.Sprintf("%.0f", cover)
	}
	if names, ok := entry["author_name"].([]any); ok {
		var authors []string
		for _, n := range names {
			if s, ok := n.(string); ok {
				authors = append(authors, s)
			}
		}
		b.Authors = strings.Join(authors, ", ")
	}
	if year, ok := entry["first_publish_year"].(float64); ok {
		y := int(year)
		b.PublishedYear = &y
	}

	if details != nil {
		if details.BooksData != nil {
			if pages, ok := details.BooksData["number_of_pages"].(float64); ok {
				p := int(pages)
				b.PageCount = &p
			}
		}
		if details.WorksData != nil {
			b.Description = extractDescription(details.WorksData["description"])
			if raw, err := json.Marshal(details.WorksData); err == nil {
				b.RawData = raw
			}
		}
	}
	return b, nil
}

// extractDescription handles the three shapes Open Library uses for `description`:
// a string, a {"value": "..."} object, or an array of those objects.
func extractDescription(v any) string {
	switch d := v.(type) {
	case string:
		return d
	case map[string]any:
		if s, ok := d["value"].(string); ok {
			return s
		}
	case []any:
		if len(d) > 0 {
			if obj, ok := d[0].(map[string]any); ok {
				if s, ok := obj["value"].(string); ok {
					return s
				}
			}
		}
	}
	return ""
}
