# WhatsWhat Refactor and Test Harness Plan

## Purpose
Build a stable, high-signal test suite before major feature changes by first making the architecture testable and predictable.

Primary goals:
- Simplicity: reduce cross-package coupling and remove accidental complexity.
- Stability: eliminate lifecycle/concurrency hazards and undefined UI-thread behavior.
- Duplication reduction: consolidate repeated context/event/state patterns.
- Testability: enable deterministic tests for app state and GTK4 behavior.

Non-goals:
- No wholesale rewrite.
- No behavior redesign unless needed to fix correctness bugs.

## Verified Baseline (Current Code State)

### Build/Test baseline
- `go test ./...` passes in this workspace (with expected cgo warnings from GTK/sqlite bindings).
- Re-verified with `go test ./... -count=1 -timeout=4m` during this investigation; result is passing with only expected cgo warnings.
- Existing focused tests cover:
  - pushname DB upsert/isolation/deletion (`db/pushnames_test.go`)
  - pending message trim invariant (`view/chat_pending_test.go`)
  - conversation group member population (`view/models/conversationmodel_test.go`)
  - message group detection (`view/models/messagemodel_test.go`)
  - contact event dispatch/update (`whatswhat_test.go`)
  - lifecycle and UI executor primitives (`view/lifecycle_test.go`, `view/uiexecutor_test.go`)
- Coverage is still low around controller orchestration and state-heavy chat/view transitions.

### Architecture hotspots and coupling (code-backed)
- `whatswhat.go` still owns app shell, domain event handling, persistence, and navigation orchestration in one type (`WhatsWhatApp`).
- `UiParent` still leaks concrete dependencies:
  - `GetChatClient() *whatsmeow.Client`
  - `GetChatDB() *db.Database`
  - in `view/view.go`
- Views directly call concrete client/store APIs:
  - chat list: conversation+message DB reads and event registration (`view/chatlist.go`)
  - chat: send/download/history request/db writes/app-state sync (`view/chat.go`)
  - profile: `GetUserInfo`, `IsOnWhatsApp`, `GetProfilePictureInfo` and direct HTTP fetch (`view/profile.go`)
  - QR: `GetQRChannel`, `Connect` (`view/qrview.go`)

### Lifecycle and thread-affinity state
- Lifecycle helper exists and is used across views (`view/lifecycle.go`).
- UI executor exists and is used in async callback paths (`view/uiexecutor.go`).
- But GTK safety is still policy-by-convention; no GTK harness enforces main-thread affinity in CI.

### Concurrency and correctness risks still blocking reliable tests
- Unsynchronized shared map access remains in history on-demand flow:
  - write path in `RequestHistory` (`whatswhat.go`)
  - read path in `handleHistorySync` (`whatswhat.go`)
- Background goroutines still mix data mutation, DB/network calls, and UI scheduling in view logic (`view/chat.go`, `view/profile.go`, `view/qrview.go`).
- Constructors still have side effects/background goroutines (`NewProfileUiView`, `NewChatView`, `NewStatusRowUi`).

### Additional findings to account for during refactor
- Current `Makefile` already defines `unit`, `race`, and `ui` targets; plan should align with these.
- Logging is mostly `fmt.Printf`/`fmt.Println` in runtime paths across app/view/db/services; noisy and hard to assert in tests.
- Current tree has ~149 direct `fmt.Print*` call sites across `whatswhat.go`, `view/*`, `db/*`, and `services/*`, confirming Step 1 is broad and should be done incrementally.
- DB path is hardcoded (`file:whatswhat.db?_foreign_keys=on` in `Initialize`), limiting isolated integration scenarios.
- There is a known TODO in history request path related to participant hash warnings/blank message side effect (`whatswhat.go`).
- Connection/protocol error surfacing is partially implemented but incomplete:
  - `showConnectionError` exists in `whatswhat.go` but is currently unused.
  - `handleCommonEvents` currently does not route `*events.ConnectFailure` or `*events.ClientOutdated`.
  - QR flow logs unknown events and does not explicitly map `"err-client-outdated"` to user-facing error copy.

## Refactor North Star

### A) Separate policy from mechanism
- Policy: deterministic state transitions and decisions (unit-testable, no GTK/network/db).
- Mechanism: adapters for GTK, WhatsMeow, sqlite, DBus, HTTP.

### B) Thin UI shell + explicit presenter/state
- GTK layer should render state and forward intents.
- No direct DB/client mutations in widget callbacks.

### C) Deterministic async model
- One injected `UIExecutor` for GTK main-thread scheduling.
- One injected `Clock` for timeouts/deadlines.
- Structured lifecycle helper reused consistently.

## Required Target Boundaries

### 1) Backend ports (use-case shaped)
Create narrow interfaces in a new package (for example `internal/ports`) and keep views/controllers depending only on these.

Minimum split needed from current call sites:
- `SessionPort`
  - `IsConnected() bool`
  - `IsLoggedIn() bool`
  - `Connect() error`
  - `AddEventHandler(func(any)) uint32`
  - `RemoveEventHandler(uint32)`
  - `DeviceJID() *types.JID`
- `MessagingPort`
  - `SendText(ctx, chatJID, text)`
  - `SendHistorySyncRequest(ctx, chatJID, count)`
  - `DownloadMedia(ctx, media)`
  - `MarkChatRead(ctx, chatJID, lastMessageTS, read)`
- `ContactsPort`
  - `GetAllContacts()`
  - `GetContact(jid)`
- `ProfilePort`
  - `GetUserInfo(jid)`
  - `IsOnWhatsApp(user string)`
  - `GetProfilePictureInfo(jid)`
- `QRPort`
  - `GetQRChannel(ctx)`

Current status (2026-02-13):
- foundational port split is in place and in active use (`SessionPort`, `MessagingPort`, `ContactsPort`, `ProfilePort`, `QRPort`);
- concrete leakage via `*whatsmeow.Client` and `*db.Database` has been removed from `UiParent`;
- remaining refinement is to make messaging APIs fully use-case-shaped (see Step 2 additions below), especially around history request and app-state/read semantics.

### 2) Persistence ports
Do not expose `*db.Database` in `UiParent`.

Minimum repositories based on actual usage:
- `ConversationRepo`
  - `GetRecent`, `Get`, `Put`, `Delete`, `DeleteAll`, `UpdateLastMessageTimestamp`
- `MessageRepo`
  - `GetBetween`, `Put`, `DeleteAll`, `DeleteAllInChat`
- `PushNameRepo`
  - `Get`, `Put`, `DeleteAll`

### 3) UI/runtime ports
- `UIExecutor { Post(func()) }` (already present)
- `Clock { Now(); AfterFunc(...) }`
- `Logger` abstraction for high-volume debug/error messages
- `HTTPDoer` (or profile image fetcher interface) for profile image download tests

## Step-by-Step Execution Plan
- Status snapshot (2026-02-13):
  - Step 0: partially complete (dependency/context API migration complete; manual login smoke still pending).
  - Step 1: complete (1a-1d finished and verified).
  - Next active step: Step 2 (controller extraction from `whatswhat.go`).

## Step 0: Dependency and Protocol Baseline Update (`go.mod` / `go.sum`)

### Scope
- Update protocol-sensitive dependencies first, before architecture extraction, to remove known runtime breakages caused by stale upstream versions (notably WhatsApp 405 client-outdated failures).
- Pin and validate versions in `go.mod`/`go.sum` as an explicit baseline step.
- Current workspace is pinned to `go.mau.fi/whatsmeow@v0.0.0-20260211193157-7b33f6289f98`; this is recent but upstream churn remains high, so re-check latest availability right before implementation branches.

### Concrete tasks
1. Upgrade `go.mau.fi/whatsmeow` to the latest compatible release.
2. Run `go mod tidy` and commit resulting `go.mod`/`go.sum` changes.
3. Re-run startup smoke test (`go run whatswhat.go`) to validate whether 405 is resolved with updated protocol data.
4. If 405 persists, capture event-level details and verify against current whatsmeow release notes/issues before any deeper app-level workaround.
5. Keep this step isolated from functional refactors so regressions are attributable to dependency changes only.

### Files likely touched
- `go.mod`
- `go.sum`

### Tests/verification
- `go test ./...`
- manual startup/login smoke check

### Exit criteria
- Project builds/tests with updated dependency lock.
- Runtime behavior no longer depends on outdated protocol assumptions.
- Connection failure reasons are programmatically detectable in app event handling.

### Validation against current tree (2026-02-13)
- `go.mod`/`go.sum` include recent `go.mau.fi/whatsmeow` and related dependency updates.
- Context-aware API call-shape migration has been applied in adapters/app code and passes compile/tests.
- `events.ConnectFailure` and `events.ClientOutdated` are now handled programmatically in app event routing.
- Remaining gap for full Step 0 closeout: manual startup/login smoke check to verify runtime protocol behavior end-to-end.

## Step 1: Project-Wide Logging Infrastructure and Error Surfacing

### Scope
- Replace ad-hoc `fmt.Printf`/`fmt.Println` with structured logging across all packages.
- Ensure critical runtime failures (especially auth/connect/protocol errors) are surfaced in the UI, not just terminal output.

### Concrete tasks
1. Introduce a shared logger abstraction package (for example `internal/logging`) with:
   - structured logger initialization
   - context/component fields
   - test logger/fake logger support
2. Inject logger into:
   - app shell/controller (`whatswhat.go`)
   - views (`view/*`)
   - services (`services/*`)
   - database layer (`db/*`) where operational errors are currently printed.
3. Replace direct print calls with leveled logs:
   - debug/info for expected lifecycle transitions
   - warn/error for recoverable failures
   - error + UI message for user-impacting failures (e.g. `ClientOutdated`, `ConnectFailure`, persistent disconnects).
4. Add explicit UI error routing for connection/protocol failures:
   - map connection events to user-facing messages
   - keep message wording actionable (e.g. “Client outdated: update dependencies/build”).
5. Add tests for:
   - log-producing paths in key handlers
   - UI error emission on connection failure events.

### API delta findings after `whatsmeow` upgrade (investigation notes)
- Verified against `go.mau.fi/whatsmeow@v0.0.0-20260211193157-7b33f6289f98`: several frequently used APIs now require explicit `context.Context` and no longer accept context-less calls.
- Compile breaks already observed in current tree confirm these call-shape changes:
  - `Store.Contacts.GetContact(ctx, jid)` (was `GetContact(jid)`)
  - `Store.Contacts.GetAllContacts(ctx)` (was `GetAllContacts()`)
  - `Client.GetUserInfo(ctx, jids)` (was `GetUserInfo(jids)`)
  - `Client.IsOnWhatsApp(ctx, phones)` (was `IsOnWhatsApp(phones)`)
  - `Client.GetProfilePictureInfo(ctx, jid, params)` (was without `ctx`)
  - `Client.Download(ctx, downloadable)` (was without `ctx`)
  - `Client.GetGroupInfo(ctx, jid)` / `Client.GetNewsletterInfo(ctx, jid)` (were without `ctx`)
  - `Client.SendAppState(ctx, patch)` (was without `ctx`)
  - `sqlstore.Container.Upgrade(ctx)` and `sqlstore.Container.GetFirstDevice(ctx)` (were without `ctx`).
- Migration requirement for this project:
  - update backend port contracts to carry `ctx` for all network/store operations (do not hide `context.Background()` inside adapters except as a temporary bridge while refactoring);
  - thread lifecycle/view cancellation contexts through `Chat`, `ChatList`, `Profile`, and app handlers so long-running requests can be canceled on navigation/dispose;
  - standardize timeout policy per operation (`GetUserInfo`, media download, profile picture fetch, group/newsletter lookups, app-state writes) and log timeout/cancel explicitly.
  - temporary state after compile-unblock patch: adapter currently uses `context.Background()` for legacy port methods; this must be removed once port signatures are made context-aware.
- Error/event surfacing relevant to Step 1 logging/UI:
  - `events.ClientOutdated` remains a first-class event and should map to actionable UI text;
  - `events.ConnectFailure` now carries `Reason` + `Message` and should be logged with structured fields (`reason_code`, `reason_text`, `message`);
  - QR flow exposes `QRChannelClientOutdated` (`Event: "err-client-outdated"`) and should route to the same user-facing outdated-client path.
- Logger compatibility findings (local module source verified):
  - `whatsmeow` uses `waLog.Logger` (`Warnf/Errorf/Infof/Debugf/Sub`), so app logger package should provide an adapter rather than duplicate logging stacks.
  - DB layer already supports `dbutil.ZeroLogger(zerolog.Logger)`, so choosing `zerolog` as the internal backend minimizes migration risk and code churn.
- Short-term compile unblock order (before broader architecture extraction):
  1. patch `internal/adapters/whatsmeow/client.go` call signatures to satisfy new upstream APIs;
  2. update `db/db_test.go` to call `container.Upgrade(context.Background())`;
  3. then re-run full build to expose remaining non-signature migration issues.

### Pre-Step-1 decisions to lock before coding
1. Confirm logging backend strategy:
   - decision: keep `zerolog` as the implementation backend;
   - decision: add `internal/logging` facade + adapters for `waLog.Logger` and `dbutil.DatabaseLogger`.
2. Confirm log format policy per environment:
   - decision: JSON in normal runtime output;
   - decision: optional console/text formatter for local debug if desired.
3. Confirm redaction policy:
   - decision: never log raw message payload bytes/media buffers;
   - decision: avoid message text/body at info level unless explicitly needed for debugging.
4. Confirm connection/protocol UI copy and severity mapping:
   - decision: `ClientOutdated` / `ConnectFailure(405)` => actionable update/build guidance in `ErrorView`;
   - decision: non-fatal disconnects => warning banner/status/reconnect affordance rather than blocking view switch.
5. Confirm migration strategy:
   - decision: staged PRs, not one-shot replacement.
   - phase 1 (Step 1a): app/event handlers + connection/protocol error paths in `whatswhat.go`.
   - phase 2 (Step 1b): remaining runtime paths in `view/*`.
   - phase 3 (Step 1c): runtime paths in `db/*` and `services/*`.
   - phase 4 (Step 1d): residual cleanup (including test-only debug prints).
6. Confirm DB query tracing policy:
   - decision: query-level trace logging stays opt-in only.
   - decision: default runtime level remains `INFO`; SQL trace enabled explicitly via environment flag (for example `WW_LOG_SQL_TRACE=1`).
7. Confirm notification callback logging policy:
   - decision: notification action/closed callbacks in `services/notification.go` log at `debug`.
   - decision: notification send/dispatch failures log at `error` with structured fields.

### Files likely touched
- new `internal/logging/*`
- `whatswhat.go`
- `view/*.go`
- `services/*.go`
- `db/*.go`

### Exit criteria
- No production path relies on plain `fmt.Print*` for operational logging.
- Critical connection/protocol failures are visible in UI error view.
- Logging output is structured and can be filtered by component/severity.

### Completion validation (2026-02-13)
- Completed phases:
  - 1a: app/event handlers in `whatswhat.go`.
  - 1b: view-layer logging migration and QR outdated routing.
  - 1c: db/services logging migration with SQL tracing opt-in.
  - 1d: residual operational logging cleanup in `whatswhat.go`.
- Implemented shared logger infrastructure and adapters:
  - `internal/logging/logging.go` (`zerolog` root/config + `waLog.Logger` adapter + message helpers).
  - package-scoped log helpers in `view/*`, `view/models/*`, `db/*`, and `services/*`.
- Connection/protocol UI error surfacing now explicit:
  - app routes `*events.ClientOutdated` and `*events.ConnectFailure`.
  - QR flow maps `"err-client-outdated"` to actionable `ErrorView` message.
- Notification logging policy is aligned:
  - callback/action-close logs at `debug`.
  - send failures log at `error` with structured context.
- DB trace logging policy is aligned:
  - query-level logs are gated by `WW_LOG_SQL_TRACE=1`.
- Verification:
  - `go test ./... -count=1 -timeout=4m` passes (with expected GTK/sqlite cgo warnings).
  - runtime `fmt.Print*` calls in production paths removed; only commented debug lines remain in `db/message.go`.

## Step 2: Extract App Controller from `whatswhat.go`

### Scope
Split `WhatsWhatApp` into:
- app shell (GTK widgets/navigation stack wiring)
- controller/service (event processing + commands)
- history sync processor (history payload -> repository actions)

### Concrete extraction targets
- Move from `whatswhat.go`:
  - `handleHistorySync`
  - `handleMessage`
  - `handleDeleteChat`
  - connection/contact handlers
  - navigation response transitions in `consumeMessages` (or isolate into view-stack coordinator)
- Replace unsynchronized `onDemandRequests` map:
  - option A: `sync.Mutex` + map
  - option B (preferred): actor-owned request registry channel
- Complete backend-port shaping pass while extracting controller:
  - replace mechanism-leaky `MessagingPort.SendHistorySyncRequest(ctx, chatJID, *types.MessageInfo, count)` with a use-case-level request API that does not require UI/controller code to construct low-level `types.MessageInfo`;
  - fold `GenerateMessageID`/app-state mark-read details behind intent-level methods (for example `RequestHistory(...)`, `MarkConversationRead(...)`) so controller/view code does not manage transport/protocol internals;
  - keep protocol-specific value construction inside adapters.

### Required state ownership decisions
- Single owner for:
  - contact cache
  - pushname cache
  - on-demand request registry
  - notification dispatch policy
- Controller outputs explicit commands/events to app shell (instead of mutating GTK directly).
- Context ownership/propagation policy to lock in Step 2:
  - reduce opportunistic `context.Background()` usage in app/view runtime paths;
  - thread lifecycle/request contexts from controller to backend ports with explicit timeout policy at use-case boundaries.

### Files likely touched
- `whatswhat.go`
- new `internal/app/controller.go`
- new `internal/app/historysync.go`
- new `internal/app/navigation.go` (if extracting queue/stack transitions)

### Tests to add
- Controller tests:
  - event in -> command(s) out
  - history sync save success/failure accounting
  - contact update merge behavior
  - delete chat routing when current view is chat/chatlist
  - logout/connect-failure policy:
    - `events.LoggedOut` with `Reason.IsLoggedOut()==true` must emit commands that clear navigation history, hide profile affordance, stop reconnect affordance, and route to `QrView`;
    - `events.LoggedOut` with non-terminal reason must keep reconnect affordance visible without forcing login-route reset;
    - `events.ConnectFailure` + `events.ClientOutdated` must emit actionable `ErrorView` payloads and never leave stale authenticated UI affordances visible.
- Request registry tests:
  - concurrent register/resolve/timeout behavior
  - cancellation on view/lifecycle teardown so stale callbacks cannot mutate visible UI.

### Exit criteria
- `whatswhat.go` is composition + GTK shell only.
- Controller can be tested without GTK.
- No shared mutable map without synchronization.

## Step 3: Extract Chat Domain State from `view/chat.go` (Highest Risk)

### Scope
Move message/history/pending transitions into pure state reducer + effect descriptors.

### Current state to extract
From `ChatUiView`:
- message ordering/merge insertion logic
- pending send state (`messagePending`, timeout, completion)
- history request state (`statusRow` loading/success/timeout/no-more-history)
- scroll intent state (`customScrolled`, `customScrollMessage`)

### Proposed structure
- `ChatState` (pure data)
- `ChatAction` (intent/event)
- `ChatEffect` (side effects to execute via ports: load DB, send message, request history)
- `ChatPresenter` (binds state+effects to GTK renderer)

### Actions/events to model explicitly
- `OpenChat(chat)`
- `InitialMessagesLoaded(messages)`
- `IncomingMessage(msg)`
- `LoadOlderRequested`
- `HistoryRequestStarted/Finished/TimedOut`
- `SendStarted/SendSucceeded/SendFailed/SendTimedOut`
- `ScrollEdgeTop`

### Tests to add
- message merge ordering (prepend/append/insert/dedup)
- nil/invalid message filtering behavior
- pending lifecycle invariants (single pending row, timeout removal, success conversion)
- history feedback transitions (`No messages`, `No more history`, `Timeout`)

### Exit criteria
- Core chat transitions are unit-tested without GTK.
- `view/chat.go` becomes renderer/event-wiring layer.
- No direct DB/client mutation in UI callbacks.

## Step 4: Presenter-ize Remaining Views

### Scope
Apply state/presenter split to ChatList/Profile/QR/Message views.

### ChatList
- Move decisions out of widget code:
  - login visibility
  - reload-on-connect/disconnect/logged-out
  - row model building and selection routing
- Stop row-level DB calls in widget update path.

### Profile
- Extract fetch/resolve logic into presenter/service:
  - user info
  - contact fallback
  - status fallback (`IsOnWhatsApp`)
  - image download via injected HTTP dependency
- Keep GTK-only image render in view.

### QR
- Presenter handles QR state machine:
  - idle/loading/code/success/error
- Explicitly model transport-level failure classes and their user-visible outcomes:
  - websocket/channel timeout/EOF/session-expired -> `error` state with retry affordance (no panic/no type-cast crash);
  - `"err-client-outdated"` -> actionable outdated-client message consistent with app-level `ClientOutdated` handling;
  - channel close while loading -> deterministic terminal/loading-exit state (no leaked goroutine or duplicate consumer).
- View only renders state + emits refresh action.

### Message/Error view
- Clarify transient/loading semantics and context handoff behavior.

### Tests to add
- ChatList presenter tests for connected/disconnected/logged-out transitions and row models.
- Profile presenter tests for status/profile picture decision branches.
- QR presenter tests for channel event sequence transitions.
- Add explicit QR event matrix coverage:
  - `loading -> code` renders QR image state;
  - `loading -> error(timeout/EOF/session-expired)` renders error state and exposes refresh;
  - `loading -> err-client-outdated` routes to actionable protocol guidance;
  - malformed/non-string payload is rejected safely and routed as error, never panic.
- Add app-shell visibility regression tests:
  - profile/header button is hidden immediately after terminal logout and remains hidden until authenticated state is re-established.

### Exit criteria
- Duplicate event/lifecycle plumbing is consolidated.
- Views are thin and deterministic via presenter tests.

## Step 5: Build Full Test Harness Layers

### Scope
Create a layered harness with clear dependency boundaries.

### Harness layers
1. Fast unit (default): pure state/controller/presenter tests.
2. DB integration: temp sqlite with migration helpers.
3. GTK integration (`gtk_ui` tag): headless widget tests with deterministic main-loop flush.
4. Optional DBus integration (`dbus_integration` tag): notifier tests behind isolated session.

### Technical tasks
- Add `internal/testkit`:
  - fake ports
  - fixture builders (`jid`, conversations, messages)
  - fake clock
  - sync UI executor + GTK loop flush helper
  - fake QR event source capable of scripted event/error/close sequences (`code`, `success`, `err-client-outdated`, timeout, EOF)
- Add build tags to isolate GTK-heavy tests.
- Refactor existing tests to avoid writing fixed `test.db` in repo root; use temp directories.
- Add GTK assertions helpers for image-bearing widgets:
  - verify QR widget visibility and paintable/texture presence after `code` event;
  - verify fallback/error label + refresh affordance after transport failure.

### Exit criteria
- Clear separation of fast vs integration tests.
- Default `go test ./...` remains fast and reliable.
- GTK tests run only with `-tags=gtk_ui` and `xvfb-run`.

## Step 6: CI Quality Gates and Migration Safety

### Scope
Harden CI and enforce incremental safety.
Define mobile runtime behavior for Alpine Linux phones: connection + notifications must continue when the UI window is closed, and stop only on explicit in-app quit/logout.

### CI pipeline
1. `go test ./...`
2. `go test -race ./...` (excluding GTK-tagged suites)
3. `xvfb-run -a go test -tags=gtk_ui ./...`

### Additional controls
- Add behavior-lock tests before each risky extraction slice.
- Require per-step PR-sized changes.
- Add smoke test that app composition starts with injected dependencies (without real network login).

### Alpine Linux Phone Runtime (background persistence + notifications)
- Platform constraints to design for:
  - default target is Alpine/OpenRC; postmarketOS now also supports optional systemd, so service strategy must support OpenRC first and allow systemd unit parity.
  - desktop notifications are session-bus scoped (`org.freedesktop.Notifications`), so background runtime must retain/attach to the active user session bus.
- Implementation requirements:
  - split runtime into `whatswhatd` (headless session + sync + notification dispatcher) and `whatswhat-ui` (GTK shell);
  - closing the GTK window must not stop `whatswhatd`; only explicit "Quit/Logout" action stops session/daemon;
  - add local IPC (unix socket) for UI->daemon commands (`open chat`, `send`, `mark read`, `logout`, `quit daemon`) and daemon->UI events (`connected`, `sync progress`, `incoming`, `errors`);
  - move DBus notifier ownership to daemon so message notifications continue while UI is closed;
  - enforce single-instance daemon lock and reconnect/backoff policy in daemon (not view layer);
  - preserve current DB file ownership/path compatibility for both daemon and UI.
- Service integration tasks:
  - OpenRC service file and packaging (`/etc/init.d/whatswhatd`) with restart policy and non-root runtime user;
  - optional systemd user unit parity for postmarketOS deployments that choose systemd;
  - XDG autostart entry for UI-only startup mode that attaches to existing daemon if present.
- Validation tasks:
  - close UI window while daemon running: incoming messages still update DB and emit notifications;
  - reopen UI: chat list/history reflects daemon-captured updates without relogin;
  - explicit in-app quit: daemon exits and notifications stop;
  - reboot/login smoke on Alpine phone image with service enabled.

### Exit criteria
- Regressions in navigation/history/send/chat rendering are caught pre-merge.
- Non-UI race gate is green in CI environment.
- On Alpine phone target, background daemon keeps session live + notifications active when UI is closed.
- Runtime stops only via explicit in-app quit/logout command path.

## Cross-Cutting Simplicity Rules (Apply Every Step)
- Interfaces stay minimal and use-case driven.
- One owner per mutable state object.
- Constructors do not start uncontrolled background goroutines where avoidable.
- No GTK updates off main-thread; everything through `UIExecutor`.
- Replace broad `fmt.Printf` with injected logger where practical.
- Keep adapters thin; keep policies in testable pure logic.

## Concrete Implementation Slices (PR-Sized)
1. Dependency baseline update (`go.mod`/`go.sum`) and startup verification. (in progress: manual runtime smoke pending)
2. Logging infrastructure package + app-wide migration. (completed)
3. Backend/store ports + adapters + `UiParent` deconcretization + fake-driven seam tests. (completed)
4. Controller extraction (contact/message/delete/history) + request registry synchronization. (next)
5. Chat state reducer extraction + existing chat view adapted to renderer.
6. ChatList presenter extraction.
7. Profile presenter extraction + HTTP dependency seam.
8. QR presenter extraction.
9. Logout/profile visibility regression tests + QR transport/error matrix tests (unit-first).
10. Testkit package + GTK-tagged harness + DB temp helpers.
11. CI workflow updates and race/UI gate stabilization.
12. Alpine mobile runtime split (`whatswhatd` + UI attach), OpenRC service packaging, and background notification validation.

## Definition of Done
- Unit tests cover:
  - app navigation/controller transitions
  - history sync processing outcomes
  - chat ordering/history/send lifecycle
  - presenter decisions for chatlist/profile/qr
  - logout/connect-failure visibility policy (header/profile/reconnect) and QR error routing
- GTK integration tests validate critical widget behavior under headless execution.
- `go test ./...` passes.
- CI race gate (non-UI) passes in configured environment.
- No known unsynchronized shared state on event/history paths.
- Mobile runtime proven on Alpine phone target: UI close does not terminate message sync/notification delivery; explicit quit/logout does.
