# Backend Challenge

A submission for the [Backend Golang Coding Test](docs/CHALLENGE.md). It has two parts:

| Part | What it is | Where |
| --- | --- | --- |
| User Management API | A Go service with REST and gRPC APIs, MongoDB persistence, and JWT authentication | This repository (see below) |
| Lottery Search System | A design proposal, no code | [docs/lottery-search-design.md](docs/lottery-search-design.md) |

## Quick start

Requirements: Docker with Docker Compose.

```bash
cp .env.example .env
# Edit .env and set JWT_SECRET to a long random value, e.g. the output of: openssl rand -hex 32
docker compose up --build
```

The REST API listens on `http://localhost:8080` and the gRPC API on `localhost:50051`.
Stop the service with `Ctrl+C`; it shuts down gracefully.

### Run without Docker

Requirements: Go 1.27+ and a MongoDB instance.

The service reads its configuration from environment variables only. It does not load `.env` itself.

```bash
export MONGO_URI=mongodb://localhost:27017
export JWT_SECRET=$(openssl rand -hex 32)
go run ./cmd/api
```

### Configuration

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `MONGO_URI` | yes | | MongoDB connection string |
| `JWT_SECRET` | yes | | Secret used to sign access tokens (HS256). At least 32 characters |
| `HTTP_PORT` | no | `8080` | REST API port |
| `GRPC_PORT` | no | `50051` | gRPC API port |
| `MONGO_DB` | no | `user_management` | Database name |
| `JWT_TTL` | no | `15m` | Access token lifetime, in Go duration format |

The service refuses to start when a required variable is missing, when `JWT_SECRET` is shorter than 32 characters, or when `JWT_TTL` is not a positive duration. A short secret includes the `change-me` placeholder in `.env.example`.

### Tests

```bash
go test ./... -cover
```

Tests use only the standard `testing` package. Unit tests replace MongoDB with hand-written mocks and need no database.

The MongoDB adapter also has integration tests that run against a real MongoDB. They are skipped unless `MONGO_TEST_URI` is set. Each test uses a fresh database and drops it afterwards, so they never touch the service's data.

To run them, start a temporary MongoDB on port 27018, so it does not clash with the one in `docker-compose.yml`:

1. Start MongoDB:

   ```bash
   docker run -d --rm --name mongo-test -p 27018:27017 mongo:8
   ```

2. Wait until it is ready. This prints `1`; if it prints an error, wait a few seconds and run it again:

   ```bash
   docker exec mongo-test mongosh --quiet --eval "db.adminCommand('ping').ok"
   ```

3. Run the tests. The expected result is `PASS` for all five tests and `coverage: 90.0% of statements`.

   Bash (Linux, macOS, Git Bash):

   ```bash
   MONGO_TEST_URI=mongodb://localhost:27018 go test -count=1 ./internal/adapters/mongo -v -cover
   ```

   PowerShell:

   ```powershell
   $env:MONGO_TEST_URI="mongodb://localhost:27018"
   go test -count=1 ./internal/adapters/mongo -v -cover
   Remove-Item Env:MONGO_TEST_URI
   ```

4. Stop MongoDB. The container removes itself:

   ```bash
   docker stop mongo-test
   ```

If every test reports `SKIP`, `MONGO_TEST_URI` was not set in the shell that ran `go test`. If port 27018 is taken, use another port in both step 1 and step 3.

## Authentication guide

1. **Register** a user with `POST /auth/register`. This route is public.
2. **Log in** with `POST /auth/login` to receive an access token.
3. **Send the token** on every other request in the `Authorization` header:

   ```
   Authorization: Bearer <access_token>
   ```

The access token is a JWT signed with HMAC-SHA256 (`HS256`) using `JWT_SECRET`. Its claims are:

| Claim | Meaning |
| --- | --- |
| `sub` | ID of the authenticated user |
| `iat` | Time the token was issued |
| `exp` | Expiry time: `iat` + `JWT_TTL` (15 minutes by default) |

A token is rejected when its signature is wrong, when it is signed with any algorithm other than `HS256`, when it has no `exp` claim, or when it has expired. There is no refresh token: log in again to get a new one.

End-to-end example:

```bash
curl -X POST http://localhost:8080/auth/register \
  -H "Content-Type: application/json" \
  -d '{"name":"Alice","email":"alice@example.com","password":"s3cret-pw"}'

TOKEN=$(curl -s -X POST http://localhost:8080/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"s3cret-pw"}' \
  | sed 's/.*"access_token":"\([^"]*\)".*/\1/')

curl http://localhost:8080/users -H "Authorization: Bearer $TOKEN"
```

## REST API

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `POST` | `/auth/register` | public | Register yourself as a user |
| `POST` | `/auth/login` | public | Exchange email and password for an access token |
| `POST` | `/users` | token | Create a user |
| `GET` | `/users` | token | List users, paginated |
| `GET` | `/users/{id}` | token | Fetch a user by ID |
| `PATCH` | `/users/{id}` | token | Update a user's name, email, or both |
| `DELETE` | `/users/{id}` | token | Delete a user |

Request and response bodies are JSON. A password is never returned.

Every response body uses the same envelope. `status` repeats the HTTP status code. A successful response carries `data`, or only `message` when there is no data to return (a deletion); an error response carries `message`.

```json
{ "status": 200, "data": { } }
```

### Register: `POST /auth/register`

Request:

```json
{ "name": "Alice", "email": "alice@example.com", "password": "s3cret-pw" }
```

Response `201 Created`:

```json
{
  "status": 201,
  "data": {
    "id": "6b0aa0b8af3e1b00e2e6a169",
    "name": "Alice",
    "email": "alice@example.com",
    "created_at": "2026-11-28T09:36:56.41Z"
  }
}
```

Rules: `name` is required (at most 100 characters), `email` must be a valid address, and `password` must be at least 8 characters and at most 72 bytes.

### Log in: `POST /auth/login`

Request:

```json
{ "email": "alice@example.com", "password": "s3cret-pw" }
```

Response `200 OK`:

```json
{
  "status": 200,
  "data": { "access_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...", "token_type": "Bearer" }
}
```

Wrong email or wrong password both return `401` with the same message.

### Create a user: `POST /users`

Same request and response as `POST /auth/register`, but requires an access token.

### List users: `GET /users?page=1&limit=20`

| Query parameter | Default | Allowed |
| --- | --- | --- |
| `page` | `1` | 1 or more |
| `limit` | `20` | 1 or more, no upper bound |

Users are ordered oldest first. Response `200 OK`:

```json
{
  "status": 200,
  "data": {
    "users": [
      {
        "id": "6b0aa0b8af3e1b00e2e6a169",
        "name": "Alice",
        "email": "alice@example.com",
        "created_at": "2026-11-28T09:36:56.41Z"
      }
    ],
    "page": 1,
    "limit": 20,
    "total": 1
  }
}
```

A page past the end returns an empty `users` array with the same `total`.

### Fetch a user: `GET /users/{id}`

Response `200 OK`: a single user object in `data`, as in the register response.

### Update a user: `PATCH /users/{id}`

Send `name`, `email`, or both. Request:

```json
{ "name": "Alicia" }
```

Response `200 OK`: the updated user object in `data`.

### Delete a user: `DELETE /users/{id}`

Response `200 OK`:

```json
{ "status": 200, "message": "user deleted successfully" }
```

### Errors

Every error has the same shape:

```json
{ "status": 409, "message": "email already in use" }
```

| Status | When |
| --- | --- |
| `400 Bad Request` | Invalid JSON, unknown field, failed validation, or invalid `page`/`limit` |
| `401 Unauthorized` | Missing, malformed, or expired token; wrong email or password |
| `404 Not Found` | No user has the given ID (`user not found`), or no route matches the path and method (`route not found`) |
| `409 Conflict` | The email is already used by another user |
| `500 Internal Server Error` | Unexpected failure; details are logged, not returned |

## gRPC API

The service definition is in [proto/user/v1/user.proto](proto/user/v1/user.proto). It exposes `CreateUser` and `GetUser`.

Both calls require the access token in the `authorization` metadata key, in the same `Bearer <token>` form as the REST API. Get a token from `POST /auth/login`.

Example with [grpcurl](https://github.com/fullstorydev/grpcurl):

```bash
grpcurl -plaintext \
  -import-path proto -proto user/v1/user.proto \
  -H "authorization: Bearer $TOKEN" \
  -d '{"id":"6b0aa0b8af3e1b00e2e6a169"}' \
  localhost:50051 user.v1.UserService/GetUser
```

Response:

```json
{
  "user": {
    "id": "6b0aa0b8af3e1b00e2e6a169",
    "name": "Alice",
    "email": "alice@example.com",
    "createdAt": "2026-11-28T09:36:56.410Z"
  }
}
```

`CreateUser` takes the same fields as `POST /users` and returns the new user in the same shape:

```bash
grpcurl -plaintext \
  -import-path proto -proto user/v1/user.proto \
  -H "authorization: Bearer $TOKEN" \
  -d '{"name":"Bob","email":"bob@example.com","password":"s3cret-pw"}' \
  localhost:50051 user.v1.UserService/CreateUser
```

| gRPC status | When |
| --- | --- |
| `UNAUTHENTICATED` | Missing or invalid token |
| `INVALID_ARGUMENT` | Failed validation |
| `NOT_FOUND` | No user has the given ID |
| `ALREADY_EXISTS` | The email is already used by another user |
| `INTERNAL` | Unexpected failure |

The generated Go code in `gen/` is committed, so building needs no extra tools. To regenerate it after changing the `.proto` file:

```bash
go run github.com/bufbuild/buf/cmd/buf@v1.75.0 generate
```

## Project structure

The code follows hexagonal architecture (ports and adapters). Dependencies point inward: adapters depend on the application, the application depends on the domain, and the domain depends on nothing but the standard library.

```
cmd/api/                  Entry point: wiring and graceful shutdown
internal/
  domain/                 User entity, validation rules, domain errors
  application/            Use cases and the ports (interfaces) they need
  adapters/
    rest/                 REST handlers, JWT middleware, logging middleware
    grpc/                 gRPC server and auth interceptor
    mongo/                MongoDB implementation of the user repository
    auth/                 bcrypt password hashing and JWT signing
  worker/                 Background task that logs the user count every 10 seconds
  config/                 Configuration from environment variables
proto/                    gRPC service definition
gen/                      Go code generated from proto/
docs/                     The original challenge and the lottery design proposal
manual/                   PDF manuals in English (EN) and Thai (TH)
```

[GLOSSARY.md](GLOSSARY.md) defines the terms used in the code and in this document.

## Assumptions and design decisions

- **Registration and user creation are two routes over one use case.** The challenge lists "user registration" and "create a new user" separately. `POST /auth/register` is public so a first user can exist; `POST /users` requires a token. Both run the same code.
- **Any authenticated user may perform any operation on any user.** The challenge defines no roles and asks only that endpoints be protected with JWT. A production system would add authorization rules, for example restricting update and delete to the user themselves or to an administrator.
- **The JWT secret must be at least 32 characters.** A short HS256 secret can be guessed offline from a single token, and whoever guesses it can forge a token for any user. 32 bytes matches the output size of SHA-256, which HS256 is built on.
- **Login takes the same time whether or not the email exists.** For an unknown email the service still hashes the password, so response time does not reveal which emails are registered. Registration still answers `409` for a taken email, as it must for a usable sign-up form.
- **The HTTP server has read, write, and idle timeouts**, so a slow or idle client cannot hold a connection open indefinitely.
- **Tokens are stateless.** The middleware checks the signature and expiry without querying the database. A deleted user's token therefore keeps working until it expires. The short default lifetime of 15 minutes limits that window.
- **Emails are case-insensitive.** An email is trimmed and lower-cased before it is stored or looked up, so `Alice@Example.com` and `alice@example.com` are the same user.
- **Email uniqueness is enforced by MongoDB.** A unique index rejects duplicates even when two requests arrive at the same moment. A check in application code alone would have a race condition.
- **User IDs are MongoDB ObjectIDs**, exposed as 24-character hex strings. The domain layer treats the ID as an opaque string. A malformed ID returns `404`, because no user can have it.
- **Only name and email can be updated**, as the challenge specifies. There is no change-password operation.
- **Passwords are hashed with bcrypt.** Passwords longer than 72 bytes are rejected, because bcrypt would otherwise silently ignore the extra bytes.
- **Listing is paginated** with `page` and `limit`. The limit has no upper bound, so a client can fetch as many users as it needs in one request.
- **The standard library is used where it is enough**: `net/http` for routing, `log/slog` for structured logs, `net/mail` for email validation. The only external dependencies are the MongoDB driver, `golang-jwt`, `bcrypt`, and gRPC.
- **Shutdown is ordered.** On `SIGINT` or `SIGTERM` the service stops accepting requests and drains the ones in flight, then stops the background worker, then disconnects from MongoDB.

## Limitations

- The MongoDB integration tests need a running MongoDB, so a plain `go test ./...` skips them. `cmd/api` (wiring only) has no tests; it is exercised by running the service.
- `limit` has no upper bound, so one request can load the whole collection into memory. A production system would cap it to protect the database and the service.
- Offset pagination (`page`/`limit`) slows down on very deep pages. Cursor-based pagination would be the next step for a large collection.
- There is no rate limiting on login and no token revocation.
- The gRPC server uses plaintext transport. Production use would add TLS.

## Manuals

For readers who want a fuller walkthrough, there are PDF manuals in English and Thai. They are an extra, not part of the challenge deliverables: this README and [docs/lottery-search-design.md](docs/lottery-search-design.md) remain the reference.

| Manual | English | Thai |
| --- | --- | --- |
| User manual: starting the service, a first session step by step, reading responses, Postman, troubleshooting | [manual/EN/user-manual.pdf](manual/EN/user-manual.pdf) | [manual/TH/user-manual.pdf](manual/TH/user-manual.pdf) |
| Lottery Search System design | [manual/EN/lottery-search-design.pdf](manual/EN/lottery-search-design.pdf) | [manual/TH/lottery-search-design.pdf](manual/TH/lottery-search-design.pdf) |
