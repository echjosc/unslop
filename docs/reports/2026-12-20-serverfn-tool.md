# serverfn.sh: call a TanStack server function directly

## Task

v0.5.0 batch, task 3. Build a verification tool for the tanstack-start-cloudflare stack that calls a server function by name with JSON input and prints the status and the decoded result or error. Ship it in the stack with its allow rule. Add `UNSLOP_BIN` to browser.sh, and add the "expect the new state before measuring it" note to the bin README.

## Changed

**Stack (tanstack-start-cloudflare)**
- `stacks/tanstack-start-cloudflare/.claude/skills/unslop-verify/bin/serverfn.sh` (new): the entry point agents run. It finds the repo root and `node`, then runs `serverfn.mjs`, passing the arguments as data.
- `stacks/tanstack-start-cloudflare/.claude/skills/unslop-verify/bin/serverfn.mjs` (new): looks up the function, encodes the input, makes the call and decodes the reply.
- `stacks/tanstack-start-cloudflare/.claude/settings.json` (new): the template's settings plus `Bash(.claude/skills/unslop-verify/bin/serverfn.sh:*)`. A stack file replaces the template file at the same path. `update` merges settings.json entry by entry, so existing repos get the one new rule.
- `stacks/tanstack-start-cloudflare.md`: what init adds, and a Verification bullet on how to use serverfn.sh in place of hand-built `curl` calls.

**Template**
- `template/.claude/skills/unslop-verify/bin/browser.sh`: `UNSLOP_BIN` runs that unslop binary instead of the one from mise or PATH. A path that isn't an executable file exits 3.
- `template/.claude/skills/unslop-verify/bin/README.md`: documents `UNSLOP_BIN`, and says that after a click that changes the page in place you should `expect` the new state before measuring.

**CLI**
- `internal/install/classes.go`: serverfn.sh and serverfn.mjs are `owned`.
- `internal/install/install.go`: both are in `liteFiles`, like the other bin tools, so a lite stack install gets the script its allow rule names.

**Tests**
- `internal/install/serverfn_test.go` (new): 7 tests, run against a fake dev server (`httptest`) and stand-in seroval and router-core packages.
- `internal/install/browser_test.go`: `TestBrowserShRunsUnslopBin` and `TestBrowserShFailsClearlyWhenUnslopBinIsNotExecutable`.
- `embed_test.go`: `TestStackSettingsAreTheTemplatesPlusReviewedAllowRules`. The stack's settings.json must equal the template's except for the reviewed extra allow rules (`expectedStackAllowRules`), so the two can't drift. `TestSettingsAllowRulesAreExactlyTheReviewedList` is unchanged and still passes.
- `internal/install/install_test.go` and `cmd/unslop/main_test.go`: the file counts for stack installs go up by 2 (the two new files).

**Docs**
- `docs/browser-tool.md`: `UNSLOP_BIN`.

## How it works

`serverfn.sh --url URL NAME [INPUT-JSON]`

**How it finds a function's id by name.**
1. It reads every `.ts`, `.tsx`, `.js`, `.jsx`, `.mts` and `.cts` file under `src/`, skipping `node_modules` and dot-folders.
2. It looks for `export const NAME = createServerFn(...)`. Exactly one file must match: none, or more than one, exits 2 and names the files.
3. The `method` inside the `createServerFn(...)` options gives GET or POST. TanStack's default is GET.
4. The id is the one TanStack Start's dev server gives the function: base64url, without padding, of `{"file":"/<path from the app root>?tss-serverfn-split","export":"NAME_createServerFn_handler"}`.

I took this from TanStack's own code (start-plugin-core 1.173):
- `compiler.js` `generateFunctionId`, dev mode: `Buffer.from(JSON.stringify({file, export})).toString("base64url")`.
- `module-specifier.js`: `file` is `/` plus the path relative to the Vite root.
- `handleCreateServerFn.js`: the export is `${variableName}_createServerFn_handler`.

In dev, the server decodes the id and loads the module, so no manifest is needed. This also means the tool works only against `pnpm dev`; production builds hash their ids.

**The call.** It sends what the app's client (`serverFnFetcher`) sends:
- Headers: `origin` and `sec-fetch-site: same-origin` (without them the server answers 403), plus `x-tsr-serverfn: true` and `accept: application/json`.
- The input, encoded as `toJSONAsync({data: input})`. A GET sends it as `?payload=`; a POST sends it as a JSON body.

**The reply.** It decodes the reply with `fromCrossJSON` and router-core's `createDefaultSerovalPlugins()`. A body holding `error` prints `error: <Name>: <message>` and exits 1, whatever the HTTP status. Other cases:

| Reply | Output | Exit |
|---|---|---|
| a result | `result:` and pretty JSON | 0 |
| `notFound()` | `error: not found ...` | 1 |
| a thrown Response, or a non-2xx status | `error:` and the body | 1 |
| a raw Response | `raw response` and the body | 0 if its status is 2xx, otherwise 1 |
| a framed (streamed) result | the raw body, with a note that it can't be decoded | 1 |

Exit 2 is bad arguments or no such function. Exit 3 is something missing: node, the app's packages, or the dev server.

**It uses the app's installed packages.** `seroval` and `@tanstack/router-core/ssr/client` come from the app's `node_modules`. They're resolved the way the app's own TanStack Start resolves them: from `@tanstack/react-start` (or `solid-start`, `vue-start`) to `@tanstack/start-client-core`, then to its `seroval` and router-core.

This matters because tripmates has two seroval versions, and the hoisted one (1.6.12) isn't the one TanStack uses (1.9.4). Resolution uses `import.meta.resolve(specifier, parent)`, which needs Node's `--experimental-import-meta-resolve` flag; serverfn.sh passes it. When the packages are missing, the tool exits 3: `none of @tanstack/react-start, @tanstack/solid-start, @tanstack/vue-start is installed in node_modules ... run 'just setup'`. Nothing is added to the project.

**Safe to allow-list.**
- The name must be a JavaScript identifier, and `$` is escaped before it goes into the search pattern.
- The input goes through `JSON.parse` and is only ever serialized.
- The URL must be `http://` on localhost, 127.0.0.1 or [::1], with no user info, the same rule as browser.sh. Only its origin is used.
- serverfn.sh `exec`s node with the arguments as argv.
- `TestServerFnShTreatsArgumentsAsData` covers all of this: `$(touch pwned)` as the name and `; touch pwned2` inside the JSON create no files, foreign, https and user-info URLs are refused, and no request is sent for any bad argument.

## Verified by

**`just check`**: passes.

```
go test ./...
ok  	github.com/echjosc/unslop	0.129s
ok  	github.com/echjosc/unslop/cmd/unslop	0.164s
ok  	github.com/echjosc/unslop/internal/browse	(cached)
ok  	github.com/echjosc/unslop/internal/install	55.237s
... shellcheck, check-no-silencing, dev-links --check, goreleaser check, go build
exit 0
```

**New tests (`go test -race -run TestServerFnSh -v`)**:

```
--- PASS: TestServerFnShReportsARefusedCallAsAnErrorDespiteStatus200
--- PASS: TestServerFnShSendsAGETsInputAsPayloadAndPrintsTheResult
--- PASS: TestServerFnShReportsAnHTTPErrorStatus
--- PASS: TestServerFnShTreatsArgumentsAsData
--- PASS: TestServerFnShFailsClearlyWithoutTheAppsPackages
--- PASS: TestServerFnShFailsClearlyWithoutADevServer
--- PASS: TestServerFnShUsage
```

The refused-call test answers HTTP 200 with an `error` body and checks for exit 1 and `error: Error: Invite not found`. It also checks the request itself: the method, the exact dev id, the `origin`, `sec-fetch-site`, `x-tsr-serverfn` and `content-type` headers, and the encoded body. When `CI` is set, these tests fail instead of skipping if node is missing, like the Chrome tests.

**As a user, on a clone of tripmates in `.tmp/tripmates`** (`pnpm install`, then local D1 migrations):

1. Installed the change with a dev build: `go build -o .tmp/unslop ./cmd/unslop`, then `../unslop update` in the clone.
   - It added serverfn.sh (executable) and serverfn.mjs.
   - It merged `+ permissions.allow  Bash(.claude/skills/unslop-verify/bin/serverfn.sh:*)` into settings.json.
2. Started the dev server with `devserver.sh start` (it printed `http://localhost:3000/`), then created a trip with `serverfn.sh ... createTrip '{"creatorName":"Ann","tripName":"Lisbon","startDate":"2027-06-01","endDate":"2027-06-05"}'`. Result: `tripId b6075c3d-…`, invite token `a68db973…`.
3. **Before the calls:** `UNSLOP_BIN=<repo>/.tmp/unslop browser.sh run` with the `before.json` scenario. The clone's pinned unslop 0.4.1 has no `expect` step, so this also exercised `UNSLOP_BIN`. Run `20261220-214056-e57f2f`, passed: `li:nth-child(1)` contains "Ann (admin)", and `li:nth-child(2)` is absent.
   - `phone/members-before.png sha256:3994adb2082b9a0c0db5d9a013514c0e170c2c6a5c50877995a31aa69e627806`
   - `1280/members-before.png sha256:3b792a96839a29815c622919af009c938067b6523c5fe2e57af22308b018f9bb`
4. **The calls.** The address line is shortened here to save space:

```
$ serverfn.sh --url http://localhost:3000/ joinTrip '{"inviteToken":"ffffffffffffffffffffffffffffffff","memberName":"Ben"}'
POST /_serverFn/eyJmaWxlIjoiL3NyYy90cmlwcy90cmlwcy5mdW5jdGlvbnMudHM_dHNzLXNlcnZlcmZuLXNwbG...
  (joinTrip in src/trips/trips.functions.ts, input {"inviteToken":"ffffffffffffffffffffffffffffffff","memberName":"Ben"})
status: 200
error: Error: Invite not found
exit 1

$ serverfn.sh --url http://localhost:3000/ joinTrip '{"inviteToken":"a68db973543c61d1d018ffbc75fb0d7b","memberName":""}'
status: 200
error: Error: Invalid join: Enter your name
exit 1

$ serverfn.sh --url http://localhost:3000/ getTrip '{"tripId":42}'
GET /_serverFn/eyJmaWxlIjoiL3NyYy90cmlwcy90cmlwcy5mdW5jdGlvbnMudHM_dHNzLXNlcnZlcmZuLXNwbGl...?payload=...
status: 200
error: not found (the function threw notFound()) {
  "isNotFound": true
}
exit 1

$ serverfn.sh --url http://localhost:3000/ joinTrip '{"inviteToken":"a68db973543c61d1d018ffbc75fb0d7b","memberName":"Ben"}'
status: 200
result: {
  "tripId": "b6075c3d-ff84-4987-a21f-6ccd75287110"
}
exit 0

$ serverfn.sh --url http://localhost:3000/ getTrip '{"tripId":"b6075c3d-ff84-4987-a21f-6ccd75287110"}'
status: 200
result: { ..., "members": [ {"name": "Ann", "role": "admin", ...}, {"name": "Ben", "role": "admin", ...} ], ... }
exit 0
```

   All three refused calls are HTTP 200 and still exit 1 with the decoded error.
5. **After the calls:** `after.json`, run `20261220-214114-0100a8`, passed: `li:nth-child(1)` contains "Ann (admin)", `li:nth-child(2)` contains "Ben (admin)" (joiners are admins in tripmates), and `li:nth-child(3)` is absent.
   - `phone/members-after.png sha256:7f3c315a594e4e8a0c263ac3a3aaca6eceb7af0a77a7a724d2427e98ca57e467`
   - `1280/members-after.png sha256:d40875bc6f16d450782ab597ea388b4f302f3f75f3b29161b75546ef176023f6`

   Only the valid call changed the list. Had the unknown-token call added "Ben", there would be a second Ben, and an empty-name call would have added a third item. The run shows exactly two members, and the getTrip readback has exactly one Ben (I re-ran the three refused calls and grepped the readback for Ben: count 1).
6. **Cleanup:**
   - `devserver.sh stop`: `stopped 6 processes; localhost:3000 is free.` (exit 0)
   - `scratch.sh clean serverfn`
   - `rm -rf .tmp/tripmates`
   - Port 3000 is free, and `~/Projects/tripmates` has no changes.
   - Both evidence runs lived in the clone's git dir, so they were deleted with it. A reviewer can't run `browser.sh show` on them; the hashes above are the record.

## Not done / deferred

- **Streamed (framed) results** are reported, not decoded. Decoding them needs start-client-core's frame decoder, and none of the calls so far has returned one.
- **Production builds** aren't supported, because their ids are hashes. The tool is for `pnpm dev` only, which is what devserver.sh runs.
- **Server functions defined other than as `export const NAME = createServerFn(`** aren't found. Examples are functions that aren't exported, or ones with a type annotation between the name and `=`. The tool exits 2 and names the pattern it looked for.
- **The bin README in the template doesn't list serverfn.sh,** because it's stack-only and the README is shared. Agents find it in `bin/` (the verify skill says to look there), and in `--help` and the stack notes.

## New dependencies

None. At runtime the tool uses the app's own installed `seroval` and `@tanstack/router-core`, and the `node` the stack's mise.toml already pins.

## Ladder suggestions

- **Duplicated settings.json.** The stack's `.claude/settings.json` copies the template's. The new test fails on drift, but a stack-level "extra allow rules" mechanism in the installer would remove the copy. Worth doing if a second stack tool needs a rule.
- **Prototype copies blocked the update.** My first `unslop update` on the clone hit a conflict because I had copied prototype files into it earlier. Lesson: install into a scratch app only through `unslop init` or `update`.
- **Evidence lives and dies with the clone.** Evidence from runs in a scratch clone is lost when the clone is deleted. A `browser.sh` option to copy a run's evidence elsewhere could keep it, but this may not be worth a feature.

## Decisions for you

- **`--experimental-import-meta-resolve`.** serverfn.sh uses this Node flag so it resolves the same seroval the app's TanStack Start uses. The flag has existed since Node 20.6 and works on 26.15. If Node ever drops it, node fails loudly at startup. The alternative is reading packages' `exports` maps by hand.
- **`UNSLOP_BIN` and the allow rule.** A command starting with `UNSLOP_BIN=... browser.sh` probably doesn't match the allow rule, which matches commands that begin with `.claude/...`, so it will ask for permission. I think that's right: it runs an arbitrary binary.
- **Lite installs.** A lite install with the stack now gets serverfn.sh and serverfn.mjs, matching the other bin tools in `liteFiles`. Say if lite should leave them out.
