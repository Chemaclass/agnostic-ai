### General

- The local server answers a request body over 1 MB with a 413 JSON error the web client can show. It sent a plain-text 400 that read as a malformed request.
- `POST /api/global/create` refuses text after its JSON body with a 400, as every other route does.
