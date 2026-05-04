# bm_project

A single-user, locally-hosted book tracker. Search Open Library, pick a book, and add it to one of three lists: **Want to Read**, **Currently Reading**, **Read**. Notes (≤250 chars) can be attached to a book while it's `currently_reading`. Once a book is marked `read`, it's immutable.

Built with Go + Gin + SQLite (pure-Go driver, no CGO). The whole app is one static binary plus a `bm_project.db` file — nothing else to install or run.

## Rules

- A book lives in exactly one of: `want_to_read`, `currently_reading`, `read`.
- Books in `read` cannot be edited or deleted (enforced by DB trigger).
- Notes can only be added while the book is `currently_reading` (enforced by DB trigger).
- Notes are capped at 250 characters.
- Moving a book to `currently_reading` stamps `started_at`; moving to `read` stamps `finished_at`.

## IMPORTANT
No other rules have been implemented in V1 just yet. right now it's just shmegular add books, update progress, update notes.

## Quick start

```bash
make run
# or, for distribution:
make build
./bin/server
```

On first run the server creates `./bm_project.db` and applies migrations automatically. Override defaults via env (or copy `.env.example` to `.env` and `source` it):

| Var        | Default              | Notes                       |
| ---------- | -------------------- | --------------------------- |
| `HTTP_ADDR`| `:8080`              |                             |
| `APP_ENV`  | `dev`                | `dev` enables Gin debug mode|
| `DB_PATH`  | `./bm_project.db`    | SQLite file path            |

## Endpoints

All under `/api/v1`. There is no auth — the server is meant to run on localhost.

### Open Library search & cache

| Method | Path                  | Description                                                                                  |
| ------ | --------------------- | -------------------------------------------------------------------------------------------- |
| GET    | `/search?title=...`   | Searches Open Library. Returns up to 5 raw search docs.                                      |
| POST   | `/books`              | Body: a search doc from `/search`. Fetches `/works` + `/books`, caches a row in `books`.     |
| GET    | `/books/:id`          | Fetch a cached book by local id.                                                             |

### Library (your three lists)

| Method | Path                       | Description                                                            |
| ------ | -------------------------- | ---------------------------------------------------------------------- |
| POST   | `/library`                 | Body: `{"book_id": <id from /books>, "list": "want_to_read"}`          |
| GET    | `/library`                 | List all entries. Optional `?list=want_to_read\|currently_reading\|read` |
| GET    | `/library/:id`             | Fetch one entry, joined with book metadata.                            |
| PATCH  | `/library/:id`             | Body: `{"list"?: "...", "current_page"?: N}`. Blocked if `read`.        |
| DELETE | `/library/:id`             | Remove from the library. Blocked if `read`.                            |
| POST   | `/library/:id/notes`       | Body: `{"page": N, "note": "..."}`. Only allowed while `currently_reading`. |
| GET    | `/library/:id/notes`       | List notes, ordered by page.                                           |

## Typical flow

```bash
# 1. Search
curl 'localhost:8080/api/v1/search?title=project+hail+mary' > search.json

# 2. Pick the result you want (e.g. results[0]) and POST it back to cache it
jq '.results[0]' search.json > doc.json
curl -X POST localhost:8080/api/v1/books \
  -H 'content-type: application/json' -d @doc.json
# → returns {"id": 1, "title": "Project Hail Mary", ...}

# 3. Add it to a list
curl -X POST localhost:8080/api/v1/library \
  -H 'content-type: application/json' \
  -d '{"book_id": 1, "list": "currently_reading"}'

# 4. Add a note while reading
curl -X POST localhost:8080/api/v1/library/1/notes \
  -H 'content-type: application/json' \
  -d '{"page": 42, "note": "loving the rocky bits"}'

# 5. Mark it read
curl -X PATCH localhost:8080/api/v1/library/1 \
  -H 'content-type: application/json' -d '{"list": "read"}'
```

## Make targets

| Target  | What it does                                       |
| ------- | -------------------------------------------------- |
| `run`   | `go run ./cmd/server`                              |
| `build` | Static binary at `bin/server`                      |
| `test`  | `go test ./...`                                    |
| `tidy`  | `go mod tidy`                                      |
| `fmt`   | `go fmt ./...`                                     |
| `vet`   | `go vet ./...`                                     |
| `clean` | Remove `bin/server` and the SQLite file            |