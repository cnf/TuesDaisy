# Funes (working name)

A personal assistant with one ongoing conversation. Phase 1: chat, web page, log,
search, backup and restore. No memory or cleanup yet: the model sees only the
recent part of the log.

## Run

    devenv shell
    go build -o build/funes .
    FUNES_MODEL_URL=http://127.0.0.1:PORT/v1 FUNES_MODEL=NAME \
    FUNES_LISTEN=127.0.0.1:8484,TAILSCALE_IP:8484 ./build/funes

There is no login: anyone who can reach a listen address can read and delete the
log. Keep it to localhost and the tailnet.

| Variable | Default | |
|---|---|---|
| `FUNES_MODEL_URL` | required | OpenAI-compatible API, ending in `/v1` |
| `FUNES_MODEL` | required | model name |
| `FUNES_API_KEY` | none | if the API needs one |
| `FUNES_LISTEN` | `127.0.0.1:8484` | comma separated |
| `FUNES_DATA` | `~/.local/share/funes` | database and forget journal |
| `FUNES_BACKUP_DIR` | `$FUNES_DATA/backups` | ideally on another machine |
| `FUNES_CONTEXT_CHARS` | `60000` | how much recent log the model gets |

## Backups

Written daily after 03:00 (or at the next start), and on `funes backup`. Kept:
7 daily, 4 weekly, 12 monthly.

    funes restore FILE          # whole log, only into an empty one
    funes restore -id ID FILE   # one message

## API

| | |
|---|---|
| `GET /api/messages?before=ID` | 50 newest, or 50 before ID |
| `POST /api/messages` `{"content": "..."}` | send, returns the reply |
| `DELETE /api/messages/ID` | forget for good (also on restores) |
| `GET /api/search?q=words` | messages with all words (prefixes match) |
| `POST /api/backup` | back up now |
