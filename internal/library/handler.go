package library

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"bm_project/internal/openlibrary"
)

type Handler struct {
	repo     *Repository
	ol       *openlibrary.Client
	cacheTTL time.Duration
}

func NewHandler(repo *Repository, ol *openlibrary.Client, cacheTTL time.Duration) *Handler {
	return &Handler{repo: repo, ol: ol, cacheTTL: cacheTTL}
}

func (h *Handler) Register(r *gin.RouterGroup) {
	r.GET("/search", h.search)
	r.POST("/books", h.createBook)
	r.GET("/books/:id", h.getBook)

	r.POST("/library", h.addToLibrary)
	r.GET("/library", h.listLibrary)
	r.GET("/library/:id", h.getLibraryEntry)
	r.PATCH("/library/:id", h.updateLibraryEntry)
	r.DELETE("/library/:id", h.deleteLibraryEntry)

	r.POST("/library/:id/notes", h.addNote)
	r.GET("/library/:id/notes", h.listNotes)
}

func (h *Handler) search(c *gin.Context) {
	title := c.Query("title")
	if title == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "title query parameter is required"})
		return
	}
	docs, err := h.ol.Search(c.Request.Context(), title)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": docs, "count": len(docs)})
}

// createBook caches an Open Library entry locally. Body is the raw search doc the client picked.
func (h *Handler) createBook(c *gin.Context) {
	var entry openlibrary.SearchDoc
	if err := c.ShouldBindJSON(&entry); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid book entry: " + err.Error()})
		return
	}
	worksKey, err := openlibrary.WorksKeyFromDoc(entry)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	existing, err := h.repo.GetBookByExternalID(c.Request.Context(), worksKey)
	stale := false
	switch {
	case err == nil:
		age := time.Since(existing.CachedAt)
		if age <= h.cacheTTL {
			slog.Info("books cache HIT", "external_id", worksKey, "id", existing.ID, "title", existing.Title, "age", age, "ttl", h.cacheTTL)
			c.JSON(http.StatusOK, existing)
			return
		}
		stale = true
		slog.Info("books cache STALE", "external_id", worksKey, "id", existing.ID, "age", age, "ttl", h.cacheTTL)
	case errors.Is(err, ErrNotFound):
		slog.Info("books cache MISS", "external_id", worksKey)
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	bookKey := openlibrary.BookKeyFromDoc(entry)
	start := time.Now()
	details, fetchErr := h.ol.FetchDetails(c.Request.Context(), worksKey, bookKey)
	if fetchErr != nil {
		slog.Warn("open library fetch failed", "external_id", worksKey, "book_key", bookKey, "err", fetchErr)
		// On a stale-refresh failure, serve the stale row rather than 502 — the user still gets data.
		if stale {
			slog.Info("serving stale row (refresh failed)", "external_id", worksKey, "id", existing.ID)
			c.JSON(http.StatusOK, existing)
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": fetchErr.Error()})
		return
	}
	slog.Info("open library fetch ok", "external_id", worksKey, "book_key", bookKey, "dur_ms", time.Since(start).Milliseconds())

	book, err := BookFromOpenLibrary(entry, details)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if stale {
		book.ID = existing.ID
		if err := h.repo.RefreshBook(c.Request.Context(), book); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		slog.Info("books cache REFRESH", "external_id", book.ExternalID, "id", book.ID, "title", book.Title)
		c.JSON(http.StatusOK, book)
		return
	}

	saved, err := h.repo.UpsertBook(c.Request.Context(), book)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	slog.Info("books cache STORE", "external_id", saved.ExternalID, "id", saved.ID, "title", saved.Title)
	c.JSON(http.StatusCreated, saved)
}

func (h *Handler) getBook(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	b, err := h.repo.GetBook(c.Request.Context(), id)
	if errors.Is(err, ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

type addToLibraryInput struct {
	BookID int64 `json:"book_id" binding:"required"`
	List   List  `json:"list"    binding:"required"`
}

func (h *Handler) addToLibrary(c *gin.Context) {
	var in addToLibraryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !in.List.Valid() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid list"})
		return
	}
	if _, err := h.repo.GetBook(c.Request.Context(), in.BookID); err != nil {
		if errors.Is(err, ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "book not found; cache it via POST /api/v1/books first"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	ub, err := h.repo.AddToList(c.Request.Context(), in.BookID, in.List)
	switch {
	case errors.Is(err, ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	default:
		full, _ := h.repo.GetUserBook(c.Request.Context(), ub.ID)
		c.JSON(http.StatusCreated, full)
	}
}

func (h *Handler) listLibrary(c *gin.Context) {
	var filter *List
	if s := c.Query("list"); s != "" {
		l := List(s)
		if !l.Valid() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid list filter"})
			return
		}
		filter = &l
	}
	items, err := h.repo.ListUserBooks(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, items)
}

func (h *Handler) getLibraryEntry(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	ub, err := h.repo.GetUserBook(c.Request.Context(), id)
	if errors.Is(err, ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, ub)
}

type updateLibraryInput struct {
	List        *List `json:"list"`
	CurrentPage *int  `json:"current_page"`
}

func (h *Handler) updateLibraryEntry(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var in updateLibraryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if in.List == nil && in.CurrentPage == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
		return
	}
	if in.List != nil && !in.List.Valid() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid list"})
		return
	}
	if in.CurrentPage != nil && *in.CurrentPage < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current_page must be >= 0"})
		return
	}
	ub, err := h.repo.UpdateUserBook(c.Request.Context(), id, in.List, in.CurrentPage)
	switch {
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, ErrImmutable):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusOK, ub)
	}
}

func (h *Handler) deleteLibraryEntry(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	err := h.repo.DeleteUserBook(c.Request.Context(), id)
	switch {
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, ErrImmutable):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	default:
		c.Status(http.StatusNoContent)
	}
}

type noteInput struct {
	Page int    `json:"page" binding:"gte=0"`
	Note string `json:"note" binding:"required,max=250"`
}

func (h *Handler) addNote(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var in noteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	n := &Note{UserBookID: id, Page: in.Page, Note: in.Note}
	err := h.repo.AddNote(c.Request.Context(), n)
	switch {
	case errors.Is(err, ErrNotReading):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusCreated, n)
	}
}

func (h *Handler) listNotes(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	notes, err := h.repo.ListNotes(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, notes)
}

func parseID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return 0, false
	}
	return id, true
}
