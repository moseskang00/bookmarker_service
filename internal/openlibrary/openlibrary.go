// Package openlibrary is a thin client for the Open Library public API.
// It supports the search → select → fetch flow used by the library handlers.
package openlibrary

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	baseURL         = "https://openlibrary.org/"
	searchEndpoint  = "search.json"
	worksEndpoint   = "works/"
	booksEndpoint   = "books/"
	defaultLimit    = 5
	defaultTimeout  = 12 * time.Second
)

type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{http: &http.Client{Timeout: 10 * time.Second}}
}

// SearchDoc is a raw search result entry from the Open Library search API.
// We pass it through verbatim so the caller can hand the same blob back when selecting.
type SearchDoc map[string]any

// Details bundles the parsed responses from /works and /books for a single book.
type Details struct {
	WorksKey  string         `json:"works_key"`
	BookKey   string         `json:"book_key,omitempty"`
	WorksData map[string]any `json:"works_data,omitempty"`
	BooksData map[string]any `json:"books_data,omitempty"`
}

func (c *Client) Search(ctx context.Context, title string) ([]SearchDoc, error) {
	if strings.TrimSpace(title) == "" {
		return nil, fmt.Errorf("title is required")
	}
	u := fmt.Sprintf("%s%s?title=%s&limit=%d", baseURL, searchEndpoint, url.QueryEscape(title), defaultLimit)
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Docs []SearchDoc `json:"docs"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse search response: %w", err)
	}
	return resp.Docs, nil
}

// FetchDetails concurrently fetches the /works and (if bookKey is set) /books endpoints.
func (c *Client) FetchDetails(ctx context.Context, worksKey, bookKey string) (*Details, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	worksID := strings.TrimPrefix(strings.TrimPrefix(worksKey, "/works/"), "works/")
	if worksID == "" {
		return nil, fmt.Errorf("missing works key")
	}
	worksURL := fmt.Sprintf("%s%s%s.json", baseURL, worksEndpoint, worksID)

	var (
		wg                     sync.WaitGroup
		worksData, booksData   map[string]any
		worksErr, booksErr     error
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		worksData, worksErr = c.getJSON(ctx, worksURL)
	}()

	if bookKey != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			booksURL := fmt.Sprintf("%s%s%s.json", baseURL, booksEndpoint, bookKey)
			booksData, booksErr = c.getJSON(ctx, booksURL)
		}()
	}
	wg.Wait()

	if worksErr != nil {
		return nil, fmt.Errorf("fetch works: %w", worksErr)
	}
	if booksErr != nil {
		// Books endpoint is best-effort; log via error wrap but don't fail the whole call
		// if we got at least works data. Caller can decide.
		return nil, fmt.Errorf("fetch books: %w", booksErr)
	}

	return &Details{
		WorksKey:  worksKey,
		BookKey:   bookKey,
		WorksData: worksData,
		BooksData: booksData,
	}, nil
}

// WorksKeyFromDoc extracts the OL works key from a raw search entry.
func WorksKeyFromDoc(d SearchDoc) (string, error) {
	if k, ok := d["key"].(string); ok && k != "" {
		return k, nil
	}
	return "", fmt.Errorf("missing 'key' field in search entry")
}

// BookKeyFromDoc returns the optional cover_edition_key from a search entry.
func BookKeyFromDoc(d SearchDoc) string {
	if k, ok := d["cover_edition_key"].(string); ok {
		return k
	}
	return ""
}

func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open library returned %d for %s", resp.StatusCode, u)
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) getJSON(ctx context.Context, u string) (map[string]any, error) {
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse json from %s: %w", u, err)
	}
	return out, nil
}
