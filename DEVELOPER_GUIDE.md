# Goblin Developer Guide

A WASM goblin is a sandboxed Go module that runs inside the execution pipeline.
It fetches external data, manages its own persistent state, and returns structured
output that feeds Claude's prompt. The platform compiles, stores, and runs it —
you only write the logic.

---

## 1. Execution Pipeline

```
load config + state
       │
       ▼
[WASM module]  ◄── JSON input (arguments + state)
       │
       │  JSON output (data + new state + skip flag)
       ▼
  skip == true? ──── yes ──► stop (no Claude, no delivery, state saved)
       │
       no
       ▼
render Claude prompt  ({wasm_data} replaced with output.data)
       │
       ▼
  Claude API
       │
       ▼
  delivery channels
       │
       ▼
  persist new state to GCS
```

If `skip` is true the pipeline stops cleanly — no Claude call, no delivery, no
noise. The state is still persisted so the next run knows where it left off.

---

## 2. JSON I/O Contract

### 2.1 Input

The host serialises this struct and writes it to your module's stdin before
invocation.

```json
{
  "goblin_id": "01JXXXXXXXXXXXXXXXX",
  "run_id":    "01JXXXXXXXXXXXXXXXX",
  "run_at":    "2026-02-22T10:00:00Z",
  "arguments": {
    // fields declared in the blueprint
  },
  "state": {
    // last persisted state, or {} on first run
  }
}
```

### 2.2 Output

Your module writes this to stdout before exiting.

```json
{
  "data":  {},     // injected into Claude's prompt as {wasm_data}
  "state": {},     // new state — host persists this after a successful run
  "skip":  false,  // true → stop pipeline cleanly, state still saved
  "error": ""      // non-empty → pipeline records error, state NOT updated
}
```

**Rules:**
- If `error` is non-empty, `state` is ignored — the previous state is preserved.
- If `skip` is true, `state` IS persisted (cursor advanced, nothing noteworthy).
- `data` can be any JSON shape. The blueprint author controls the prompt.

### 2.3 Prompt injection

The blueprint's prompt uses `{wasm_data}` as the injection point:

```
You monitor social media accounts on behalf of a user.
New posts since last check:

{wasm_data}

Identify anything noteworthy — product launches, major announcements, regulatory
news. If nothing is noteworthy, say so briefly.
```

`{wasm_data}` is replaced with the JSON-encoded `output.data` before the prompt
reaches Claude.

---

## 3. SDK

Import the SDK in your module:

```bash
go get github.com/ai-goblins/goblin-sdk
```

```go
import sdk "github.com/ai-goblins/goblin-sdk"
```

### 3.1 Types

```go
// Input is the envelope the host writes to stdin before invoking the module.
type Input struct {
    GoblinID  string
    RunID     string
    RunAt     time.Time
    Arguments map[string]any  // blueprint-declared fields
    State     map[string]any  // previous run's state, or {} on first run
}

// Output is the envelope your module writes to stdout before exiting.
type Output struct {
    Data  map[string]any  // injected into Claude prompt as {wasm_data}
    State map[string]any  // new state to persist
    Skip  bool            // true = nothing to report
    Error string          // non-empty = pipeline records error, state not saved
}

// HTTPResult is returned by HTTPGet.
type HTTPResult struct {
    Status int     // HTTP status code
    Body   string  // response body
    Error  string  // non-empty if the request was rejected or failed
}
```

### 3.2 Functions

```go
// ReadInput reads and decodes the JSON input envelope from stdin.
// Arguments and State are always non-nil maps.
func ReadInput() (Input, error)

// WriteOutput encodes out and writes it to stdout.
func WriteOutput(out Output)

// WriteError writes an error output envelope and exits with code 1.
// Use this for unrecoverable failures.
func WriteError(err error)

// HTTPGet makes an HTTP GET request via the goblin host function.
// Only available in WASM builds (wasip1). Returns a stub error in plain Go.
// The host validates the URL against AllowedDomains before sending.
func HTTPGet(url string) (HTTPResult, error)
```

---

## 4. Host Functions

WASM has no network access by default. The platform exposes a controlled set of
host functions via the `goblin` import module. The SDK wraps all of them — you
never touch the host ABI directly.

### 4.1 `http_get`

```go
result, err := sdk.HTTPGet("https://feeds.example.com/rss")
if err != nil {
    return sdk.Output{}, err
}
if result.Error != "" {
    // request was rejected by the host or the server returned an error
}
```

The platform checks the requested hostname against the blueprint's
`AllowedDomains` list before sending. Requests to unlisted domains are rejected
with a non-2xx status — no panic, no crash.

`AllowedDomains` is declared in the blueprint:

```json
"allowed_domains": [
  "feeds.feedburner.com",
  "www.reddit.com",
  "www.youtube.com"
]
```

Only `http://` and `https://` schemes are permitted. All redirects are
re-validated against the allowlist.

### 4.2 Planned host functions

| Function | Purpose |
|----------|---------|
| `goblin.http_post` | POST with body |
| `goblin.log` | structured log line visible in run logs |

---

## 5. State Management

Each goblin gets a dedicated JSON object in GCS:

```
gs://{bucket}/goblin-state/{goblin_id}.json
```

The host reads this before the run and passes it as `input.State`. Your module
returns its desired new state in `output.State`. The host writes it back after
the run completes without error.

**You own the state schema entirely.** The host treats it as an opaque JSON blob.

On the first run, `state` arrives as `{}`. Initialise whatever structure you need
and return it. Example cursor state for a feed monitor:

```json
{
  "cursors": {
    "https://www.youtube.com/feeds/videos.xml?channel_id=UCxxx": {
      "last_seen_id":    "yt:video:abc123",
      "last_checked_at": "2026-02-22T10:00:00Z"
    },
    "https://www.reddit.com/user/someuser.rss": {
      "last_seen_id":    "t3_xyz789",
      "last_checked_at": "2026-02-22T10:00:00Z"
    }
  }
}
```

---

## 6. Writing a Module

### 6.1 Project structure

```
my-goblin/
  main.go          ← WASM entry point: reads input, calls run(), writes output
  goblin.go        ← business logic (testable as plain Go, no WASM required)
  goblin_test.go
  go.mod
```

The split is deliberate. `main.go` is a thin bridge between the SDK envelope and
your logic. `goblin.go` contains the real code and is unit-testable with
`go test` — no WASM toolchain needed.

### 6.2 main.go skeleton

```go
package main

import (
    sdk "github.com/ai-goblins/goblin-sdk"
)

func main() {
    input, err := sdk.ReadInput()
    if err != nil {
        sdk.WriteError(err)
        return
    }
    output, err := run(input)
    if err != nil {
        sdk.WriteError(err)
        return
    }
    sdk.WriteOutput(output)
}
```

### 6.3 goblin.go skeleton

```go
package main

import (
    sdk "github.com/ai-goblins/goblin-sdk"
)

func run(input sdk.Input) (sdk.Output, error) {
    // 1. read cursor from input.State
    // 2. fetch data via sdk.HTTPGet
    // 3. filter new items
    // 4. if nothing new → return sdk.Output{Skip: true, State: <updated state>}
    // 5. return data + updated state
}
```

### 6.4 Parsing arguments and state

`input.Arguments` and `input.State` both arrive as `map[string]any`. That is
what Go's JSON decoder produces when there is no target type — every JSON value
becomes a generic Go type (`string`, `float64`, `bool`, `[]any`,
`map[string]any`).

Working directly with `map[string]any` is tedious and error-prone. The idiomatic
pattern is to define typed structs with `json:` tags and use a JSON round-trip to
convert:

```go
type goblinArgs struct {
    Name         string  `json:"name"`
    EarliestHour int     `json:"earliest_hour"`
    LatestHour   int     `json:"latest_hour"`
}

func parseArgs(raw map[string]any) (goblinArgs, error) {
    // Set defaults before unmarshaling so missing keys keep them.
    a := goblinArgs{Name: "friend", EarliestHour: 8, LatestHour: 20}

    data, err := json.Marshal(raw)
    if err != nil {
        return goblinArgs{}, fmt.Errorf("marshal args: %w", err)
    }
    if err := json.Unmarshal(data, &a); err != nil {
        return goblinArgs{}, fmt.Errorf("unmarshal args: %w", err)
    }
    return a, nil
}
```

Step by step:

1. **Marshal** — `map[string]any` is serialised back to JSON bytes. This is
   cheap; the data was JSON when it arrived on stdin.
2. **Unmarshal** — `json.Unmarshal` maps the bytes into the typed struct using
   the `json:` struct tags, handling nested types (slices, nested structs) for
   free.

Use the same pattern for state:

```go
type goblinState struct {
    LastSentDate string `json:"last_sent_date,omitempty"`
    Cursor       string `json:"cursor,omitempty"`
}

func parseState(raw map[string]any) (goblinState, error) {
    var s goblinState
    data, err := json.Marshal(raw)
    if err != nil {
        return goblinState{}, fmt.Errorf("marshal state: %w", err)
    }
    if err := json.Unmarshal(data, &s); err != nil {
        return goblinState{}, fmt.Errorf("unmarshal state: %w", err)
    }
    return s, nil
}
```

And the reverse — converting a typed struct back to `map[string]any` for
`output.State`:

```go
func saveState(s goblinState) map[string]any {
    data, _ := json.Marshal(s)
    var m map[string]any
    _ = json.Unmarshal(data, &m)
    return m
}
```

This keeps your business logic fully typed while satisfying the SDK's
`map[string]any` envelope.

### 6.5 Making it testable

`sdk.HTTPGet` only works in WASM builds. To keep your business logic testable
with plain `go test`, inject the HTTP dependency rather than calling
`sdk.HTTPGet` directly:

```go
// goblin.go
type fetcher func(url string) (string, error)

func run(input sdk.Input, fetch fetcher) (sdk.Output, error) {
    // ... call fetch(url) instead of sdk.HTTPGet(url)
}
```

```go
// main.go
func main() {
    input, err := sdk.ReadInput()
    if err != nil {
        sdk.WriteError(err)
        return
    }
    output, err := run(input, func(url string) (string, error) {
        result, err := sdk.HTTPGet(url)
        if err != nil {
            return "", err
        }
        if result.Error != "" {
            return "", fmt.Errorf("http_get %s: %s", url, result.Error)
        }
        return result.Body, nil
    })
    if err != nil {
        sdk.WriteError(err)
        return
    }
    sdk.WriteOutput(output)
}
```

```go
// goblin_test.go — no WASM, no network, pure Go
func TestRun_NothingNew(t *testing.T) {
    input := sdk.Input{
        Arguments: map[string]any{"feeds": []any{"https://example.com/rss"}},
        State:     map[string]any{},
    }
    stubFetch := func(url string) (string, error) {
        return `<rss version="2.0"><channel></channel></rss>`, nil
    }

    output, err := run(input, stubFetch)
    if err != nil {
        t.Fatal(err)
    }
    if !output.Skip {
        t.Error("expected Skip=true when no items")
    }
}
```

---

## 7. Building

### Requirements

- Go 1.21 or later (native WASI support — no TinyGo needed)

### Compile to WASM

```bash
GOOS=wasip1 GOARCH=wasm go build -o my-goblin.wasm .
```

### Run unit tests (no WASM needed)

```bash
go test ./...
```

---

## 8. Security Constraints

The sandbox enforces hard limits regardless of what your module does.

| Constraint | Limit |
|-----------|-------|
| Execution time | 30 seconds |
| Memory | 64 MB |
| Network | `http_get` only, allowlisted domains |
| Filesystem | none (stdin/stdout only) |
| Subprocesses | none |
| Imports | only the `goblin` host module |

A module that exceeds any limit is terminated. The pipeline records an error.

---

## 9. Coming Soon

| Feature | Description |
|---------|-------------|
| `PUT /api/blueprints/:id/source` | Upload source tarball, trigger Cloud Build compilation |
| `GET /api/blueprints/:id/compile-status` | Poll compilation progress |
| `GET /api/blueprints/:id/wasm` | Download compiled binary |
| `goblin.http_post` | POST with body |
| `goblin.log` | Structured log line visible in run logs |
