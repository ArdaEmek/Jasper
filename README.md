# Jasper

A lightweight, S3-compatible cloud storage server written in Go. Self-host your own object storage with a familiar S3 API — store, retrieve, and manage objects without relying on AWS.

## Features

- **HTTP/3 (QUIC) + HTTP/2 + HTTP/1.1** — dual-stack server with automatic protocol upgrade via `Alt-Svc`
- S3-compatible REST API
- Bucket & object management
- **Public and private objects** — objects are private by default; `x-amz-acl: public-read` makes an object readable without credentials
- **Instant multipart completion** — parts are kept as separate files and served as one logical object (no data copying)
- **Bounded uploads** — `PutObject` and `UploadPart` accept bodies up to 5 GiB
- **Signed bodies** — the SHA-256 in `x-amz-content-sha256` is compared with the received body; on a mismatch nothing is stored or deleted
- **Checksums** — a CRC32, CRC32C, CRC64NVME, SHA-1, SHA-256 or `Content-MD5` sent with an upload is compared with the received body; on a mismatch nothing is stored
- **Streaming uploads** — `aws-chunked` bodies (signed and unsigned, with trailing checksums) are decoded; chunk signatures are not verified yet
- **Conditional writes** — `If-None-Match: *` and `If-Match` are honored on `PutObject` and `CompleteMultipartUpload`
- **Timeout protection** — request and streaming timeouts are enforced where supported
- PostgreSQL-backed metadata storage
- TLS 1.3 enforced when a certificate is set
- Token-based admin authentication
- CORS middleware
- Graceful shutdown support
- Docker support for easy deployment

## Getting Started

### Prerequisites

- [Go 1.27.5+](https://golang.org/dl/)
- [Docker](https://www.docker.com/get-started) (optional, for containerized deployment)
- [Make](https://www.gnu.org/software/make/)
- [OpenSSL](https://www.openssl.org/) (for generating TLS certificates)
- [PostgreSQL 18+](https://www.postgresql.org/) (included in `docker-compose.yml`)
- [dbmate](https://github.com/amacneil/dbmate) (for database migrations)

### Installation

1. Clone the repository

```bash
git clone https://github.com/ArdaEmek/jasper.git
cd jasper
```

2. Copy the example environment file and configure it

```bash
cp env.example .env
```

Set `DB_PASSWORD`, and use the same password in `DATABASE_URL`.

3. Generate TLS certificates (optional, for HTTPS and HTTP/3)

```bash
mkdir -p certs
openssl req -x509 -newkey rsa:2048 -nodes -keyout certs/key.pem -out certs/cert.pem -days 365 -subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1,IP:::1"
```

> **Windows / Git Bash Users:** If you receive a format error for the subject name, Git Bash is likely trying to convert the path. Use `//CN=localhost` instead (with two slashes):
> ```bash
> openssl req -x509 -newkey rsa:2048 -nodes -keyout certs/key.pem -out certs/cert.pem -days 365 -subj "//CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1,IP:::1"
> ```

Then set both paths in `.env`:

```
CERTIFICATE_PUBLIC_KEY=./certs/cert.pem
CERTIFICATE_PRIVATE_KEY=./certs/key.pem
```

> **Note:** For production, use a certificate from a trusted CA (e.g., Let's Encrypt). For local development, you can trust the self-signed cert by adding it to your OS certificate store.

4. Start the database (skip this if you already have a PostgreSQL 18+ server)

```bash
docker compose up -d --wait db
```

5. Apply database migrations

```bash
make migrate
```

6. Run the application

```bash
make run
```

With a certificate, the server starts on `https://localhost:8080` (both TCP for HTTP/1.1+HTTP/2 and UDP for HTTP/3). Without one, it starts on `http://localhost:8080` (HTTP/1.1 only), so use `http://` in the examples below.

### Pull the published Docker image

Images are published to GitHub Container Registry once the tests pass:

| Tag | Contents |
|-----|----------|
| `latest` | The newest release |
| `X.Y.Z`, `X.Y` | A specific release, or the newest patch of `X.Y` (published from a `vX.Y.Z` git tag) |
| `nightly` | The newest commit on `dev`; may be unstable |
| `nightly-<commit>` | A specific `dev` commit |

```bash
docker pull ghcr.io/ardaemek/jasper:latest
```

> **Note:** `nightly` can include database migrations that aren't in a release yet. Give it its own database and storage directory, separate from your real data.

For a private package, authenticate first with a GitHub token that has `read:packages`:

```bash
echo "$CR_PAT" | docker login ghcr.io -u YOUR_GITHUB_USERNAME --password-stdin
```

The image contains the server binary, migration files, and `dbmate`. Mount your TLS
certificates and provide the database and other settings with environment
variables when starting it. The application listens on port `8080` by default. Both
TCP and UDP access are required when HTTP/3 is enabled.

The image also contains the database migrations and `dbmate`. Run migrations as a
separate one-shot task before starting Jasper:

```bash
docker run --rm \
  --env-file jasper.env \
  ghcr.io/ardaemek/jasper:latest \
  migrate up
```

The same image can then be started normally. For production, use a fixed version instead of `latest`:

```bash
docker run -d \
  --name jasper \
  --env-file jasper.env \
  -p 8080:8080 \
  -p 8080:8080/udp \
  -v ./certs:/app/certs:ro \
  -v jasper_data:/app/data \
  ghcr.io/ardaemek/jasper:latest
```

`DATABASE_URL` must be available to the migration task. For HTTPS and HTTP/3, the
server container also needs `CERTIFICATE_PUBLIC_KEY` and `CERTIFICATE_PRIVATE_KEY`;
when using the example certificate mount, set them to `/app/certs/cert.pem` and
`/app/certs/key.pem`.

> **Important:** Uploaded files are stored in `STORAGE_DIR`, which defaults to `/app/data`. Keep the `jasper_data` volume, or the files are lost when the container is removed, for example during an update. If `jasper.env` has another `STORAGE_DIR`, mount the volume there. Older versions of `env.example` had `/data`.
>
> Never let two Jasper servers use the same `STORAGE_DIR`. At startup, Jasper empties the `.jasper-tmp` folder in it, which holds the uploads that are still running.

The consuming project should run the migration task successfully before rolling out
the Jasper container; Jasper does not apply migrations automatically during server
startup. The database must already be running: if Jasper can't reach it,
the server stops with an error.

### HTTP/3 Protocol Upgrade

HTTPS is enabled when the certificate paths are set. HTTP/3 also needs `HTTP3_ENABLED=true`; with `false`,
Jasper uses HTTPS with HTTP/1.1 and HTTP/2 only. Without a certificate, Jasper runs only a plain HTTP/1.1
server and traffic is not encrypted. Only do this on your own machine or behind a proxy that handles HTTPS.
If a path is set but the file can't be read, the server doesn't start.

Browsers discover HTTP/3 automatically:

1. First request connects via TCP (HTTP/1.1 or HTTP/2 over TLS)
2. Server responds with the `Alt-Svc: h3=":8080"` header
3. Subsequent requests upgrade to HTTP/3 (QUIC over UDP)

> **Chrome + self-signed certs:** Chrome won't upgrade to HTTP/3 with untrusted certificates. Either add the cert to your OS trust store or launch Chrome with `--origin-to-force-quic-on=localhost:8080`.

### Behind a Reverse Proxy

A proxy such as Caddy or nginx can handle HTTPS for Jasper. Leave both certificate paths empty, so Jasper runs on plain HTTP.

The proxy must not change the URL or the `Host` header, because S3 signatures are made from both. File names with `//` also only work if the proxy keeps them as they are.

**Caddy** does this by default:

```caddy
s3.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Don't add `uri`, `rewrite` or `handle_path`, they change the URL.

**nginx** needs these settings inside your HTTPS `server` block:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;  # No slash at the end, or nginx changes the URL
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;  # Or links in answers start with http://
    client_max_body_size 0;            # The default refuses uploads over 1 MB
    proxy_request_buffering off;       # Don't save the whole upload in nginx first
}
```

> **Important:** Port `8080` is not encrypted in this setup, so don't open it to the internet. With Docker, use `-p 127.0.0.1:8080:8080` instead of the two `-p` options above.

## Environment Variables

There are no default values. If a required variable is missing, the server stops and names it. `env.example` has an example for each. The Docker image already sets `PORT`, `HTTP3_ENABLED` and `STORAGE_DIR`.

| Variable                 | Description                          | Required           |
|--------------------------|--------------------------------------|--------------------|
| `PORT`                   | Port the server listens on (TCP + UDP) | Yes              |
| `HTTP3_ENABLED`          | `true` or `false`: the HTTP/3 (QUIC) server and `Alt-Svc` advertisement (needs a certificate) | Yes |
| `STORAGE_DIR`            | Local directory for object storage   | Yes                |
| `CERTIFICATE_PUBLIC_KEY` | Path to TLS certificate (PEM)        | No, empty for plain HTTP |
| `CERTIFICATE_PRIVATE_KEY`| Path to TLS private key (PEM)        | No, empty for plain HTTP |
| `DB_HOST`                | PostgreSQL host                      | Yes                |
| `DB_PORT`                | PostgreSQL port                      | Yes                |
| `DB_DATABASE`            | Database name                        | Yes                |
| `DB_USERNAME`            | Database user                        | Yes                |
| `DB_PASSWORD`            | Database password                    | Yes                |
| `DB_SCHEMA`              | Database schema                      | Yes                |
| `ADMIN_ENDPOINT_ENABLED` | `true` or `false`: admin endpoints   | Yes                |
| `ADMIN_ENDPOINT_KEY`     | Admin endpoint authentication token  | If the admin endpoints are enabled |

## API Endpoints

### Admin Endpoints
Admin endpoints require the `ADMIN_ENDPOINT_KEY` in the `Authorization` header.

| Method | Endpoint         | Description        |
|--------|------------------|--------------------|
| `GET`  | `/admin/user`    | Get user by ID (requires JSON body: `{"id": 1}`) |
| `POST` | `/admin/user`    | Create a new user (requires JSON body: `{"username": "user", "email": "user@example.com"}`) |
| `POST` | `/admin/apikey`  | Generate API key for user (requires JSON body: `{"user_id": 1, "permission_level": "read_write"}`). Levels: `read`, `write`, `read_write` and `full_access` (same as `read_write`) |
| `GET`  | `/admin/apikey`  | Get all API keys for user (requires JSON body: `{"id": 1}`) |

### S3-Compatible Endpoints
S3 endpoints require AWS Signature V4 authentication via `Authorization` header or presigned URLs. The one exception is reading a public object (see [Public Objects](#public-objects)).

The bucket must be in the path (`https://host/my-bucket/photo.jpg`), not in the host name (`https://my-bucket.host/photo.jpg`). Some SDKs use the host name by default. In the JavaScript SDK, set `forcePathStyle: true`.

With the header `x-amz-expected-bucket-owner`, a request to an existing bucket returns `403 AccessDenied` if the bucket belongs to someone else. The owner is the Jasper user ID, such as `1`.

<details>
<summary><strong>Bucket Operations</strong></summary>

| Method | Endpoint    | Description         |
|--------|-------------|---------------------|
| `GET`  | `/`      | List all buckets owned by the authenticated user |
| `GET`    | `/{bucket}`       | List objects in a bucket (`ListObjectsV2`) |
| `HEAD`   | `/{bucket}`       | Check if a bucket exists and belongs to you |
| `GET`    | `/{bucket}?location` | Get the bucket location (always `us-east-1`) |
| `PUT`    | `/{bucket}`       | Create a new bucket. The name has 3-63 lowercase letters, digits, dots or hyphens, as in S3; `admin` is not allowed |
| `DELETE` | `/{bucket}`       | Delete an empty bucket (`BucketNotEmpty` if it still has objects or unfinished multipart uploads) |

</details>

<details>
<summary><strong>Object Operations</strong></summary>

| Method | Endpoint            | Description                               |
|--------|---------------------|-------------------------------------------|
| `PUT`    | `/{bucket}/{key}` | Upload/overwrite an object (optional `x-amz-acl: public-read`) |
| `GET`    | `/{bucket}/{key}` | Retrieve object (supports `Range` requests; anonymous if the object is public) |
| `HEAD`   | `/{bucket}/{key}` | Get object metadata without downloading (anonymous if the object is public) |
| `DELETE` | `/{bucket}/{key}` | Delete an object |
| `PUT`    | `/{bucket}/{key}?acl` | Make an existing object public or private with `x-amz-acl` |
| `GET`    | `/{bucket}/{key}?acl` | Show who can read an object (owner only) |

</details>

<details>
<summary><strong>Multipart Uploads</strong></summary>

> **Note:** Completing a multipart upload does not copy any data. Each uploaded part stays on disk as its own file, and the object is stored as an ordered list of segments that is read back as one continuous object. Completion time therefore does not depend on object size, and range requests that cross part boundaries are supported.
>
> Unfinished uploads are cancelled and their parts deleted after 24 hours without a new part.

| Method | Endpoint                                       | Description                     |
|--------|------------------------------------------------|---------------------------------|
| `POST` | `/{bucket}/{key}?uploads`                  | Create a multipart upload (optional `x-amz-acl: public-read`) |
| `PUT`  | `/{bucket}/{key}?partNumber=n&uploadId=id` | Upload a part |
| `POST` | `/{bucket}/{key}?uploadId=id`              | Complete a multipart upload |
| `GET`  | `/{bucket}/{key}?uploadId=id`              | List parts of a multipart upload |
| `DELETE` | `/{bucket}/{key}?uploadId=id`              | Abort a multipart upload and remove part files   |
| `POST` | `/{bucket}?delete`                         | Multi-Object Delete (Batch delete objects) |

</details>

#### Range Requests
GET requests support the standard HTTP `Range` header for partial downloads:
```
Range: bytes=0-1023     # First 1024 bytes
Range: bytes=500-       # From byte 500 to end
Range: bytes=-500       # Last 500 bytes
```

The server responds with `206 Partial Content` and the appropriate `Content-Range` header. A single range is supported; malformed or multi-range headers are ignored and the full object is returned.

#### Conditional Reads
`GetObject` and `HeadObject` support `If-Match`, `If-None-Match` and `If-Modified-Since`. An unchanged file is answered with `304 Not Modified` and isn't downloaded again. If a request has both, `If-None-Match` is used and the date is ignored.

With `If-Unmodified-Since`, a file that changed after the date returns `412 PreconditionFailed`. The date is ignored if the request also has `If-Match`.

#### Conditional Writes
`PutObject` and `CompleteMultipartUpload` support these headers. The check and the write are atomic, so of several simultaneous creates only one succeeds.

| Header | Effect | Otherwise |
|--------|--------|-----------|
| `If-None-Match: *` | Write only if the key doesn't exist yet | `412 PreconditionFailed` |
| `If-Match: "etag"` | Write only if the object still has this ETag | `412 PreconditionFailed`, or `404 NoSuchKey` if it doesn't exist |
| `If-Match: *` | Write only if the object already exists | `404 NoSuchKey` |

`DeleteObject` supports `If-Match` too, with an ETag or `*`. Otherwise it returns `412 PreconditionFailed`.

#### Unsupported Operations
`GET`, `PUT` and `DELETE` requests for features Jasper doesn't have, such as `?tagging`, `?policy`, `?versionId`, `?renameObject`, `x-amz-copy-source` or `?acl` on a bucket, return `501 NotImplemented` and change nothing. In a multi-object delete, only the entries with a `VersionId` or `LastModifiedTime` are refused.

Requests with headers Jasper can't act on are refused the same way: `x-amz-server-side-encryption*`, `x-amz-object-lock-*`, `x-amz-bucket-object-lock-enabled`, `x-amz-tagging`, `x-amz-grant-*`, `x-amz-website-redirect-location`, `x-amz-write-offset-bytes` and `x-amz-if-match-last-modified-time`. Files are stored unencrypted, so if your tool always asks for encryption, turn that option off.

#### Request Limits and Timeouts

- `PutObject` and `UploadPart` reject request bodies larger than **5 GiB** with `EntityTooLarge`.
- `CompleteMultipartUpload` and multi-object delete requests accept XML bodies up to **2 MiB**.
- A multi-object delete request can contain up to **1000** keys, as in S3.

## Public Objects

Objects are **private by default**. To make an object publicly readable, upload it with the standard `x-amz-acl: public-read` header (or `ACL: "public-read"` in an SDK). `private` is also accepted. `bucket-owner-read` and `bucket-owner-full-control` mean the same as `private`, because only the bucket owner can upload. Any other ACL value returns `NotImplemented`.

```bash
aws s3 cp photo.jpg s3://my-bucket/photo.jpg --acl public-read --endpoint-url https://localhost:8080
```

For multipart uploads, set the ACL on `CreateMultipartUpload`; the finished object inherits it.

To change an existing object, use `PutObjectAcl`. `GetObjectAcl` shows the current setting:

```bash
aws s3api put-object-acl --bucket my-bucket --key photo.jpg --acl public-read --endpoint-url https://localhost:8080
aws s3api get-object-acl --bucket my-bucket --key photo.jpg --endpoint-url https://localhost:8080
```

`PutObjectAcl` only reads the `x-amz-acl` header. An ACL sent as XML or with `x-amz-grant-*` headers returns `NotImplemented`.

How public access behaves:

- **Anonymous access covers `GET` and `HEAD` of a single object only.** Listing, uploading, deleting, and every other operation still require a signed request.
- **Private and missing keys look the same.** An anonymous request for a private object or for a key that doesn't exist returns `AccessDenied`, so keys can't be probed.
- **Overwriting resets visibility.** Uploading over a public key without `public-read` makes it private again, as in S3.
- **Headers on downloads:** every file is sent with `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`, also through presigned links, so uploaded HTML and SVG can't run scripts with your server's privileges. Anonymous responses use `Cache-Control: public, max-age=300`, authenticated ones `Cache-Control: private, no-store`. A `Cache-Control` sent with the upload replaces both defaults, also for private objects.
- **Making an object private again** works at once on the server, but browsers and proxies can still show their saved copy for 5 minutes, or as long as the `Cache-Control` of the object says.

## Supported S3 Operations

| Operation | Status | Notes                                      |
|-----------|--------|--------------------------------------------|
| **Bucket Operations** | |                                            |
| CreateBucket | ✅ | Supported                                  |
| DeleteBucket | ✅ | Supported                                  |
| ListBuckets | ✅ | Supported                                  |
| HeadBucket | ✅ | Supported                                  |
| GetBucketLocation | ✅ | Always `us-east-1`                         |
| **Object Operations** | |                                            |
| PutObject | ✅ | Supported (`private` and `public-read` ACLs, conditional writes) |
| GetObject | ✅ | Supported (anonymous for public objects, `response-*` options for signed requests) |
| HeadObject | ✅ | Supported (anonymous for public objects)   |
| DeleteObject | ✅ | Supported (Multiple objects supported)     |
| CopyObject | ❌ | Not yet implemented                        |
| **Multipart Upload** | |                                            |
| CreateMultipartUpload | ✅ | Supported (`private` and `public-read` ACLs) |
| UploadPart | ✅ | Supported                                  |
| CompleteMultipartUpload | ✅ | Supported (Virtual-stitching, conditional writes) |
| ListParts | ✅ | Supported                                  |
| AbortMultipartUpload | ✅ | Supported                                  |
| **Object Listing** | |                                            |
| ListObjects | ✅ | Supported (folders with `delimiter`) |
| ListObjectsV2 | ✅ | Supported (folders with `delimiter`) |
| **ACL & Permissions** | |                                            |
| PutObjectAcl | ✅ | Supported (`x-amz-acl` header only)        |
| GetObjectAcl | ✅ | Supported                                  |
| **Tagging** | |                                            |
| PutObjectTagging | ❌ | Not yet implemented                        |
| GetObjectTagging | ❌ | Not yet implemented                        |

## Usage Examples

### Creating a Bucket
```bash
aws s3 mb s3://my-bucket --endpoint-url https://localhost:8080
```

### Uploading an Object
```bash
aws s3 cp myfile.txt s3://my-bucket/myfile.txt --endpoint-url https://localhost:8080
```

### Uploading a Public Object
```bash
aws s3 cp myfile.txt s3://my-bucket/myfile.txt --acl public-read --endpoint-url https://localhost:8080
```

### Downloading an Object
```bash
aws s3 cp s3://my-bucket/myfile.txt ./myfile.txt --endpoint-url https://localhost:8080
```

### Downloading a Public Object Without Credentials
```bash
curl https://localhost:8080/my-bucket/myfile.txt
```

### Getting Object Metadata (HEAD)
```bash
aws s3api head-object --bucket my-bucket --key myfile.txt --endpoint-url https://localhost:8080
```

### Range Request Example
```bash
curl -H "Range: bytes=0-99" https://localhost:8080/my-bucket/myfile.txt
```

## Makefile

Run build make command with tests
```bash
make all
```

Build the application
```bash
make build
```

Run the application
```bash
make run
```

Start Jasper and the database in Docker
```bash
make docker-run
```

Stop Jasper and the database
```bash
make docker-down
```

DB integration tests
```bash
make itest
```

Live reload the application
```bash
make watch
```

Run the test suite
```bash
make test
```

Clean up binary from the last build
```bash
make clean
```

## License

MIT License — see [LICENSE](LICENSE) for details.
