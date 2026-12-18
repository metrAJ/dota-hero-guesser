# Hero guessing game based on Dota 2 matches 
A real-time solo/multiplayer game built with GO. The main purpose of the game is to guess the correct Hero based on in-game bought items, match outcomes and hero attributes.
## Tech Stack
The main goal of this project was to practice core backend mechanics, so I deliberately utilized the standard library (net/http) over heavy web frameworks.
* **Backend:** Golang, `net/http`
* **Database:** PostgreSQL + GORM
* **Authentication:** Custom JWT + Redis-backed Ticket system for WebSocket connection upgrades
* **Frontend:** HTML, CSS and basic JS
## Multiplayer 
The game includes a solo experience built with standard RESTful GET/POST requests.
<img width="1856" height="934" alt="image" src="https://github.com/user-attachments/assets/66c3b919-f2be-4346-b864-7d3fa7cbcf2e" />
Because predicting builds is much more interesting when competing against others, I also built a real-time Duel Mode using gorilla/websocket.
<img width="1858" height="936" alt="image" src="https://github.com/user-attachments/assets/424698eb-1ccc-462f-93df-2e8feed97f37" />
* Concurrency: Handled concurrent game states by utilizing the Actor model with Go channels and goroutines (avoiding mutex locks).
* Resilience: The backend safely handles unexpected player disconnections with corresponding game state updates.
* Reconnection: Players are allowed a 30-second window to seamlessly reconnect to an active duel after a connection loss.
## Architecture Overview
A single binary, `cmd/server`, handles user authentication, the API routes and the real-time WebSocket game flows.
It also runs a background scraper job (`internal/scraper`): on startup and then every 30 minutes it syncs heroes and
items from OpenDota and turns recent real matches into new puzzles.
## How to run
1. **Clone the repository**
2. **Start external services:** PostgreSQL and Redis
3. **Environment Variables:** create a `.env` file with your DB credentials and JWT secret:
```
# Required. JWT_SECRET must be at least 32 characters.
JWT_SECRET =
TOKEN_EXPIRATION_HOURS =

DB_HOST =
DB_USER =
DB_PASSWORD =
DB_NAME =
REDIS_ADDR =

# Optional (defaults: SERVER_PORT=8080, DB_PORT=5432).
SERVER_PORT =
DB_PORT =
DB_SSLMODE =
DB_TIMEZONE =
REDIS_PASSWORD =
# Docker Compose only: host port Redis is published on.
REDIS_PORT =

# Optional background scraper (defaults: true, 30m, 20).
SCRAPER_ENABLED =
SCRAPER_INTERVAL =
SCRAPER_GAMES_PER_RUN =
```
4. **Run the server:**
```bash
go run ./cmd/server
```
There is no separate seeding step: the scraper job fills an empty database on the first run (heroes, items and
`SCRAPER_GAMES_PER_RUN` matches) a minute or two after startup, then adds more every `SCRAPER_INTERVAL`.
The scraper waits a second between OpenDota calls; keep `SCRAPER_GAMES_PER_RUN` modest if you use the free API tier.

### With Docker Compose
With the `.env` above in place (the compose file overrides the DB/Redis hosts):
```bash
docker compose up -d --build   # postgres, redis and the server (which also runs the scraper job)
```

## Tests
```bash
go test ./...
```
The repository tests are integration tests: they run against a real, seeded
PostgreSQL when the environment variables above are set, and are skipped otherwise.

