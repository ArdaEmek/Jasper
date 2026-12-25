# Code Guidelines

How code in Jasper is written.

## Where code goes

| Folder | Contents |
|--------|----------|
| `cmd/api` | Start and shutdown only |
| `internal/server` | Server setup and middleware for all requests |
| `internal/server/routes/bucket` | S3 handlers, one operation per file |
| `internal/server/routes/admin` | Admin handlers, one resource per file |
| `internal/server/utils` | Helpers shared by handlers, and the request and response types (`types.go`) |
| `internal/database` | All SQL, one file per table or topic, plus request authentication (`auth.go`) |
| `internal/filesystem` | All access to stored files |
| `db/migrations` | Database changes |

- Handlers don't contain SQL and don't open files themselves.
- `utils` may import `database` and `filesystem`, never the other way around.

## File names

- Lowercase with underscores: `put_object.go`, `save_body.go`.
- S3 handlers are named after the S3 operation, action first: `GetBucketLocation` is in `get_bucket_location.go`.
- Deleting objects uses the short form `del`: `del_object.go`, `delObjectHandler`.
- Tests are named after the behavior: `conditional_read_test.go`, `upload_limit_test.go`.
- Migrations are created with `dbmate new`, action first: `add_object_segments`. Always write both `migrate:up` and `migrate:down`. Never edit a migration that is already released.

## Names

| What | Style | Example |
|------|-------|---------|
| S3 handler | operation + `Handler` | `getBucketLocationHandler` |
| Admin handler | resource + method | `userGET`, `apikeyPOST` |
| Router per HTTP method | method + `Router` | `getRouter` |
| Database method | verb + thing (+ `By` + field) | `GetObjectByKey`, `ListBucketsByOwnerId` |
| Constructor | `New`, or `New` + type | `NewIdleReader` |
| Function that returns a bool | `is...` | `isFeatureSupported` |
| Known error | `Err` + reason | `ErrNoSuchUpload` |
| S3 response helper | starts with `S3` | `S3Fail`, `S3HandleError` |
| XML type | ends with `Request` or `Response` | `ListPartsResponse` |
| Receiver | one or two letters of the type | `h *Handler`, `fm *fileManager` |

- A name says exactly what the code does: `isEveryAmzHeaderSigned`, not `isEveryHeaderSigned`, because only `x-amz-*` headers are checked.
- Write `ID` in new Go names: `uploadID`, `FileID`. Fields of an existing type keep its style.
- XML names are copied exactly from S3, for example `UploadId`. JSON names use underscores: `user_id`.
- Export a name only if another package uses it.

## Code style

- Run `gofmt`. In GoLand: Ctrl+Alt+L.
- Imports: standard library and `s3/internal/...` in the first group, other packages in a second group.
- Handle errors first and return early. Avoid `else` after a `return`.
- Leave an empty line after an `if` block that returns.
- Use `cmp.Or` for fallback values:

```go
contentType := cmp.Or(r.Header.Get("Content-Type"), "application/octet-stream")
```

- Read the query once if you need it more than once: `query := r.URL.Query()`.
- Use constants instead of numbers: `http.StatusNotFound`, `http.MethodGet`.
- ETags are stored without quotes. Add them in the response with `` `"` + etag + `"` `` and remove them from requests with ``strings.Trim(etag, `"`)``.
- Use the standard library first. Add a package only if it saves a lot of code.

## Handlers

A handler does its work in this order: read the context values, check the input, load from the database, check access, do the work, answer.

```go
func (h *Handler) listPartsHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)

	mu, err := h.db.GetMultipartUpload(r.Context(), uploadID)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}
```

- Only handlers and middlewares answer the client. Helpers and database methods return an error, so you can always see in the handler where a request ends:

```go
saved, err := utils.SaveBody(w, r, fs)
if err != nil {
	utils.S3HandleError(w, r, err)
	return
}
```

- The handler finds the problem itself: `utils.S3Fail(w, r, code, message)`.
- A helper finds the problem: `return nil, S3Error{Code: "BadDigest", Message: "..."}`. Return other errors with their cause, `S3HandleError` logs them and answers `InternalError`.
- A database method or helper returns an error: `utils.S3HandleError(w, r, err)`. Add new `Err...` values there.
- Both `S3Fail` and `S3HandleError` need a `return` after them.
- A new S3 code also needs its status in `s3StatusMap`.
- Use the message from the [S3 error list](https://docs.aws.amazon.com/AmazonS3/latest/developerguide/ErrorResponses.html), word for word. Write your own only if S3 has none.
- Success with XML: `utils.S3Response`. Admin routes answer JSON with `utils.SuccessResponse` and `utils.ErrorResponse`.
- Save request bodies with `utils.SaveBody` and read XML bodies with `utils.ReadXMLBody`; both check the signed hash. Read other bodies through `http.MaxBytesReader` and `utils.NewIdleReader`.
- Database writes that must finish use `context.WithoutCancel(r.Context())`, so a client that disconnects can't stop them halfway.
- Check that `filesystem.GetInstance()` isn't nil **before** you change the database.

## Database

- The first parameter is `ctx context.Context`.
- Write SQL keywords in capitals and pass values as `$1`, `$2`. Never build SQL from user input.
- Changes that belong together go in one transaction or one statement.
- If a row must exist, return an `Err...` value when it is missing. Compare errors with `errors.Is`.
- Methods used by handlers are also added to the `Service` interface.

## Errors and logs

- Error texts are lowercase, without a dot, and keep the cause: `fmt.Errorf("open segment %s: %w", id, err)`.
- Logs start with a capital letter: `log.Printf("Failed to delete file %s: %v", id, err)`. No `\n` at the end, `log` adds it.
- Log an error once, where it is handled.
- Never log secret keys, passwords or signatures, and never send internal error details to the client.

## Comments

- Explain **why**, not what the next line does.
- Start with a capital letter and keep it to one line if possible.
- Comments above a function start with its name: `// SaveBody stores the request body...`.
- A shortcut with a known limit is marked: `// shortcut: chunk signatures are not verified, ...`.

## Tests

- Every bug fix gets a test that fails without the fix. Say in a comment what used to go wrong.
- Use only the standard `testing` package.
- Several cases go in a table called `cases`, with `c` as the loop variable.
- Failure messages say `want X, got Y`.
- Handler tests use `httptest` and a small fake database that embeds `stubDB` or `database.Service`.
- Database tests use `newTestDB(t)` and need Docker.
- Before a commit: `go vet ./...` and `go test ./...`.

## Git

- Fixes go on `dev`, features on `feat/<name>`. Both reach `master` through a pull request.
- Commit messages: `type(scope): what changes`, lowercase, no dot at the end. The scope is optional.
  - Types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `ci`
  - Scopes: the package or area, such as `auth`, `bucket`, `database`, `filesystem`, `server`, `docker`
- One topic per commit.
- Update the README in the same change when the behavior for users changes.
