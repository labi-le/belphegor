# Architecture

Belphegor keeps the clipboard of several machines in sync. Every node is an equal
participant: it watches its own clipboard, announces changes to the peers it is
connected to, and serves the data when a peer asks for it. There is no server and no
shared database.

The design optimizes for three things: a copy never blocks on the network, a large
file never sits in RAM, and a loop between two nodes that keep re-injecting each
other's clipboard terminates.

## 1. Topology

Each node listens on one port and keeps a set of outbound and inbound connections.
Connections are symmetric: both sides can open streams. Discovery adds peers over
UDP multicast with TTL 2, which can cross one router hop; `--connect` adds a peer
explicitly.

There is no relaying in the normal flow. A `Request` is always sent to `announce.From`,
which is the node that created the content, so the body comes from the origin over a
direct connection. A node that received the content does hold it in `lastMsg` and
`Channel.Get` would serve it, but nothing ever asks: the announce it rebroadcasts keeps
the origin's ID.

An announce does travel one hop further than the content. A node that receives a copy
rebroadcasts the announce with `From` still set to the origin, so a third node learns
that the copy exists. That third node can only act on it with its own direct connection
to the origin, and `handleAnnounce` drops the announce outright when that link is
missing.

A node identity is stable across restarts, so a reconnect is recognised as the same
peer: `node.addPeer` closes the stale connection before inserting the new one. The
insert itself is `sync.Map.LoadOrStore`, so the replacement only takes effect if the
old entry is already gone. When the old entry is still there, the new peer is never
stored and nothing re-inserts it later: the old connection's cleanup deletes the key,
after which the map simply has no entry for that peer. The new connection stays live
but unregistered for its whole lifetime, so broadcasts never reach it, and its own
cleanup finds nothing to delete.

## 2. Identity

`pkg/id` wraps `bwmarrin/snowflake`. The node part of a snowflake ID is 10 bits,
derived from the xxHash of the first interface that is up and has a MAC address, or
taken from `BELPHEGOR_NODE_ID` when set. Message IDs come from the same generator,
so `id.Author(msgID)` recovers the node that created the message without any extra
field on the wire. That is how a receiver tells "this is mine, do not write it back
to my clipboard" from "this came from a peer".

Device metadata (`domain.Device`) carries the node ID, `user@hostname` and `GOARCH`.
It travels in the handshake and in the discovery payload.

## 3. Startup

`cmd/cli/main.go` does the wiring, in this order:

1. Parse flags, build `node.Options` (`DefaultOptions` picks a random port in
   7000..7999, QUIC, one minute read and write deadlines).
2. Take a single instance lock on `$TMPDIR/belphegor.lck`. A second process exits.
3. Open the file store under `--file_save_path` (`$TMPDIR/bfg_cache` by default).
4. Build the TLS config from `--secret`.
5. Construct `node.Node` with a transport, a clipboard backend, a peer map and a
   `channel.Channel`.
6. Dial `--connect` if given, start discovery in a goroutine, then enter `Node.Start`,
   which listens and accepts connections forever.

`internal/transport` is an interface (`Transport`, `Listener`, `Connection`,
`Stream`), not a concrete library. Two implementations exist: QUIC via `quic-go` and
TCP via `crypto/tls` plus `hashicorp/yamux`, which supplies the stream multiplexing
that TCP lacks. Both use the same TLS config, so the security model does not depend
on the transport. Peer streams use `peer.deadlineStream`; the handshake stream is
written raw, so the read and write deadlines do not apply to it.

## 4. Wire protocol

`proto/` holds the event envelope plus `Message`, `Announce`, `RequestMessage`,
`Handshake` and `Device`:

```protobuf
message Event {
  google.protobuf.Timestamp Created = 1;
  oneof Payload {
    Message   Message   = 2;
    Handshake Handshake = 3;
    Announce  Announce  = 4;
    Request   RequestMessage = 6;
  }
}
```

One event is one stream. The protobuf envelope is framed by a 4 byte big-endian
length prefix and written first, and for `Message` events the raw payload follows on
the same stream, so the receiver never has to buffer the body to decode the header.
`internal/protocol` maps between the generated types and the domain types, and
recycles `Event` and `Timestamp` structs through `sync.Pool` to keep allocations per
message low. `pkg/protoutil` takes the `vtprotobuf` generated fast path when the
message implements `MarshalToSizedBufferVT`, and falls back to the reflective
`proto.Marshal` otherwise.

`Mime` is an enum with `TEXT`, `IMAGE` and `PATH`. `PATH` is a file: the payload on
the wire is the file content and `Message.Name` carries the file name.

Four event types cover the whole protocol:

| Event | Direction | Purpose |
| --- | --- | --- |
| `Handshake` | both, once per connection | version, device metadata, listen port |
| `Announce` | origin to peers | "I have new content with this hash and size" |
| `Request` | peer to origin | "send me message N" |
| `Message` | origin to peer | header plus raw body |

## 5. Connection lifecycle

A new connection runs one handshake stream. Both sides write their `Handshake` and
read the peer's, so the exchange is symmetric and works for dialed and accepted
connections alike (`internal/node/handshake.go`). A major version difference aborts the
handshake and abandons the connection: `handleConnection` returns nil and only the
handshake stream is closed, so the transport connection is not explicitly closed. The
comparison is on the leading integer of the version string, and an untagged build
reports `freshest`, which never mismatches.

After the handshake the connection becomes a `peer.Peer` and gets a receive loop.
`Peer.Receive` accepts streams and handles each one in its own goroutine, so a slow
file transfer does not block an announce.

## 6. Copy path (local to remote)

1. The clipboard backend detects a change and sends an `eventful.Update` on a
   channel. Watched content is deduplicated by xxHash in every backend. On write,
   `wl_clipboard`, `x11`, `mac`, `null` and `android` mark the hash with
   `Deduplicator.Mark`, while `wlr` and Windows raise a debounce barrier (200 ms) so
   their own write is ignored instead of hashed.
2. `Node.monitor` turns the update into a `domain.Message` with a fresh snowflake ID,
   compares it against the previous message by ID and by `(mime, contentHash)`, and
   drops it on a match.
3. `Channel.Send` stores it as `lastMsg` and pushes it to the consumer channel.
   `lastMsg` is what a peer will later be served from.
4. The monitor sees its own message (`msg.From == my ID`), does not write it back to
   the clipboard, and broadcasts an `Announce` to every connected peer.

Nothing large crosses the network at this point. Only the announce, which is a few
dozen bytes.

## 7. Paste path (remote to local)

1. A peer receives the `Announce` and checks the size against `--max_file_size`. An
   oversized announce is dropped, and if it belongs to a batch an empty slot is
   recorded so the batch can still complete.
2. It compares the announce hash with `lastMsg`; content that is currently on the
   clipboard is not requested. Files still held in the `servedFiles` FIFO are not
   covered by this check, so they can be requested again once their announce has aged
   out of `announceHistory`.
3. Otherwise it sends `Request(id)` on a new stream.
4. The origin looks the ID up in `Channel.Get` and streams `Message` plus the body
   back. For a file it re-reads from disk through `os.Open`.
5. The receiver decodes the header. `PATH` payloads go to `internal/store`, which
   streams to disk with a 1 MiB buffer and replaces the body with the saved path.
   `TEXT` and `IMAGE` are read into a buffer of exactly `ContentLength`.
6. The message enters the local `Channel`, the monitor writes it to the clipboard
   (a batch part waits in the collector until the whole batch is complete, section 9),
   and the node rebroadcasts the announce with `From` still set to the origin, so
   peers it is connected to learn about the copy. Only a peer with its own direct
   connection to the origin can act on that announce.

The pull model is what makes the design work for large files: the transfer only starts
when a peer actually wants the content, and a file is streamed from disk on the sending
side and into the file store on the receiving side, so neither end buffers it. Text and
images are inherently in memory on both ends; they are small and capped by
`--max_file_size` as well.

`Channel.Get` serves the current `lastMsg` plus a five entry FIFO of recent file
messages; only `PATH` messages enter that FIFO. Text and images are therefore served
only while they are still the newest message. A peer that asks for a superseded text
copy gets no reply at all: the request stream was already closed by the requester
after writing, so the origin logs a debug line and returns. Nothing retries, because
the announce that triggered the request is already in `announceHistory` and will not
be processed twice. That is deliberate: the clipboard has one current value, and
re-sending stale text to a node that just connected is worse than sending nothing.

## 8. Loop prevention

Four checks stand between two nodes and an infinite ping-pong:

1. The backend `Deduplicator` keeps the xxHash of the last value it saw, so a repeated
   selection is not reported twice. `wlr` and Windows suppress their own writes with a
   debounce barrier; the other backends mark the hash they just wrote.
2. `Message.Duplicate` compares ID, then mime plus content hash, before the message
   reaches the channel.
3. `Channel.updateLastMsg` rejects a message identical to `lastMsg`.
4. `announceHistory` is a five entry FIFO keyed by content hash, applied to incoming
   announces (`peer.handleStream` calls `Channel.Announce`). The same announce arriving
   from several peers is therefore handled once, so a node issues one `Request` instead
   of one per path. `DuplicateByAnnounce` then suppresses the request when `lastMsg`
   already holds that content. It compares only `lastMsg`, so a file still in the
   `servedFiles` FIFO is not covered by this check.

## 9. Batches

Copying several files at once produces one `Update` per file plus a shared
`BatchID` and `BatchTotal`. The ID is xxHash over each file's path, size and
modification time, masked to a positive int64. Each file travels as its own message,
which keeps a single huge file from blocking the others.

`channel.BatchCollector` groups parts by `BatchID`. When the count matches
`BatchTotal`, the parts are joined into one payload and written to the clipboard once,
so the target desktop sees a single multi-file paste instead of N separate ones. For
files the join is the newline-separated path list that `text/uri-list` consumers
expect: the `wlr` backend runs it through `rfc8089.FormatURIList`, which turns each
line into a `file://` URI.

Two properties follow from the implementation and are worth knowing:

- Parts are sorted with `bytes.Compare` before joining, so the paste order is bytewise,
  not the order in which the files were selected.
- An incomplete batch expires after three minutes and is dropped silently. A refused
  part (too large) is added as an empty slot so the batch finishes rather than waiting
  for a file that will never arrive.

The sequence is drawn in `docs/file_batching.puml`.

## 10. Clipboard backends

`pkg/clipboard/eventful` defines the contract:

```go
type Eventful interface {
    Watch(ctx context.Context, upd chan<- Update) error
    Write(t mime.Type, src []byte) (int, error)
}
```

The desktop backends are selected at build time through Go build tags, not at runtime,
because each one pulls in platform specific code. `pkg/clipboard/android` is the
exception: it carries no build tag and is not wired into `pkg/clipboard` at all.

| Backend | Build | Mechanism |
| --- | --- | --- |
| `wlr` | default on Linux | native `ext_data_control_v1` over `deedles.dev/wl`, pure Go |
| `wl_clipboard` | `-tags wl_clipboard` | polls `wl-paste` every 3s, writes with `wl-copy` |
| `x11` | `-tags x11` | `jezek/xgb` with the XFixes extension |
| `windows` | default on Windows | `user32`, `shell32`, `kernel32` through `syscall`, clipboard format listener |
| `mac` | default on macOS | AppKit through `purego.Dlopen`, no cgo |
| `android` | not dispatched here | no build tag and no `pkg/clipboard` wiring; the mobile host instantiates it |

The `wlr` backend is event driven: it binds the data control device and reacts to
selection changes. The `wl_clipboard` backend exists for compositors without
`ext_data_control_v1` and trades latency for compatibility. `WL_CLIPBOARD_TICK`
overrides its polling interval.

`eventful.Update` is the only thing the core sees. It carries data or a path, size,
mime, hash and the optional batch fields, which is why the node does not need to know
which platform it runs on.

## 11. Security model

TLS 1.3 everywhere, no plaintext mode, and no fallback to an older version.

Certificates are self-signed and generated at startup. There is no CA and no
hostname check, so `InsecureSkipVerify` is set and replaced by
`VerifyPeerCertificate`, which compares the raw Ed25519 public key of the peer
certificate with the local one. `--secret` is a seed, not a transmitted key: both
sides derive the same keypair from `sha256(secret)` and the handshake succeeds only
when the public keys match. The secret itself never appears on the wire.

Consequences worth stating plainly:

- An empty secret generates a random ECDSA key and the verifier accepts a peer that
  also has none. Any node on the LAN that speaks the protocol can then connect and
  read or write the clipboard.
- A mismatched secret is not an error the user has to handle: `ConnectTo` logs
  `ErrSecretMismatch` at warn level and returns nil, so discovery keeps working and
  only the offending pair stays disconnected.
- Discovery beacons are UDP multicast to `239.255.255.250` with multicast TTL 2, so they
  normally stop at the first router but can cross one hop. Anything farther needs an
  explicit `--connect`, and then the secret is the only thing guarding the link.

## 12. Discovery

`internal/discovering` wraps `schollz/peerdiscovery`. The beacon payload is a full
`Handshake` event, so a discovered node already knows the peer's port and can dial it
without a second round trip. `network.IsLocalIP` drops any address that belongs to a
local interface, which otherwise shows up as a self-discovery on Linux. Beacons repeat
every `--discover_delay` (30 seconds by default).

Beacons always leave from the library's fixed discovery port, 9999, regardless of
`--port`; the listening port only travels inside the beacon payload. A firewall rule
for discovery therefore has to allow UDP 9999 inbound, and the TCP/QUIC port separately.

`--max_peers` is checked on outbound dials only: `ConnectTo` refuses once the peer map
is full, and the same value is passed to discovery as its limit. An inbound connection
is not counted against it, so a node on a busy network can end up holding more peers
than the flag says.

## 13. Limits

| Limit | Flag | Default | Enforced at |
| --- | --- | --- | --- |
| Peers | `--max_peers` | 10 | outbound dial, discovery limit |
| File size | `--max_file_size` | 512 MiB | announce, message receive |
| Files per copy | `--max_clipboard_files` | 15 | clipboard read, update channel buffer |
| Read deadline | `--read_timeout` | 1m | per stream |
| Write deadline | `--write_timeout` | 1m | per stream |
| Batch lifetime | none | 3m | batch collector |

An oversized announce is dropped before any transfer starts. If it belongs to a batch,
an empty slot is recorded so the remaining parts can still complete. An oversized
`Message` that arrives anyway is passed to `peer.sendNack`, which records that same
empty slot for a batch part and leaves a non-batch message with nothing recorded. The
stream is then closed, not reset. On QUIC `Close` shuts only the send direction while
`Reset` cancels both, and the receiver is the side that closes, so the origin's write
is not aborted; it stops at its own write deadline or finishes into the window.

## 14. Package map

| Path | Responsibility |
| --- | --- |
| `cmd/cli` | flag parsing, wiring, service install |
| `internal/node` | orchestrator: peers, monitor loop, handshake, discovery adapter |
| `internal/peer` | one connection: stream dispatch, request handling, size checks |
| `internal/channel` | current message, announce FIFO, batch collector |
| `internal/protocol` | domain to protobuf mapping, event codec |
| `internal/transport` | transport interface, QUIC and TCP implementations |
| `internal/security` | TLS config, secret to keypair, peer verification |
| `internal/store` | file store with path traversal checks |
| `internal/discovering` | UDP peer discovery |
| `pkg/clipboard` | clipboard backends and the `Eventful` contract |
| `pkg/id` | snowflake node and message IDs |
| `internal/types/domain` | domain events, no protobuf or network imports |

## 15. Non-goals

- No clipboard history on the remote side. The peer holds the current value, not a
  log of everything ever copied.
- No relaying or mesh routing. Peers talk directly or not at all.
- No synchronization of the clipboard after the fact. A node that was offline during
  a copy does not receive it on reconnect.
- No configurable file de-duplication. It exists only as a side effect: `FileStore`
  writes to `<dir>/<BatchID>/<Name>` and returns `ErrFileExists` when a file of the
  same size is already there, so an identical file list copied again is not downloaded
  a second time. The message is still announced and its path still injected.

## 16. Technology

- Go 1.26; goreleaser builds every desktop target with `CGO_ENABLED=0`, so the release
  binaries are static and need no runtime libraries
- QUIC via `quic-go`, TLS 1.3, yamux for the TCP fallback
- Protocol Buffers proto3, pooled encode and decode
- xxHash for content and batch identity
- `deedles.dev/wl`, `jezek/xgb`, `ebitengine/purego`, `syscall` for platform access
