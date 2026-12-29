# Manual Laravel validation

On 2026-12-29 UTC, Docket detected and classified changes in a real upstream
Laravel app. A synthetic `GET /status` task went from a failing Laravel feature
test to a passing one. The full Laravel suite did **not** pass without an
application key, and the passing task test was not attributed to a Git commit.

## Environment and scope

- Docket `6ab441d71d996f1302df9acf89314c83cba94f84`, built with
  `go build -o "$DELTA_SCRATCH_DIR/docket" ./cmd/docket` on elementary OS 8.1
  (Ubuntu 24.04 base), Linux amd64, Go 1.27.4, Git 2.43.0 and PHP 8.4.1.
- App: public `laravel/laravel` tag `v12.0.0`, commit
  `fd51890716808d984eb467cc668b5b3a247161da`. The source archive was brought
  up to the full tracked tree using a shallow fetch of the tag. The local
  `validation/status-route` branch started clean at that commit. No commits
  were created and nothing was pushed.
- Composer 2.8.12 (PHAR matched the published SHA-256) ran
  `composer.phar install --prefer-dist --no-interaction --no-plugins --no-scripts --no-progress`
  via PHP with a 240-second timeout and scratch home/cache. It exited 0 and
  warned that the Composer version was outdated. The tag ships no lockfile;
  this run resolved 112 packages, including `laravel/framework` 12.78.0 and
  PHPUnit 11.5.58. The generated lockfile was moved outside the app into
  scratch before observing clean Git status. Lockfile SHA-256:
  `f23da4b32f9641e2a8ee2e28f54ad5c1100746585bd2535c8448c002a1d5a5ff`.
  A new dependency resolution may differ.
- The app, dependencies, and Docket workspace were disposable scratch data.
  External access was limited to public upstream source and dependencies.
  No private data, credentials, `.env`, `APP_KEY`, system settings changes,
  or running database or HTTP server were needed.

## Laravel test evidence

Task: `GET /status` must return HTTP 200 and exactly `{"status":"ok"}`.
Commands ran from the app with a fresh environment, scratch `HOME`,
`APP_ENV=testing`, `DB_CONNECTION=sqlite`, and `DB_DATABASE=:memory:`.

| Check | Observed result |
| --- | --- |
| `php artisan --version` | `Laravel Framework 12.78.0`. |
| `php artisan test --no-ansi` on the clean app | Exit 2: 1 passed, 1 failed, 1 assertion. Upstream `Tests\Feature\ExampleTest` raised `MissingAppKeyException`. |
| `php artisan test --no-ansi --filter=StatusEndpointTest` before registering the route | Exit 1: 1 failed, 1 assertion. Expected HTTP 200, got 404. |
| Same filtered command after registering the route | Exit 0: 1 passed, 2 assertions (`assertOk` and `assertExactJson`). |
| `php artisan test --no-ansi` after the change | Exit 2: 2 passed, 1 failed, 3 assertions. The task test passed; the same upstream web example still raised `MissingAppKeyException`. |

The final scratch change registered `routes/status.php` through the `then`
callback in `bootstrap/app.php`, outside Laravel's session/cookie `web`
middleware group. The route returned `response()->json(['status' => 'ok'])`.
`tests/Feature/StatusEndpointTest.php` called `getJson('/status')` through
Laravel's test kernel without disabling middleware. An earlier attempt to put
the route in `routes/web.php` also hit `MissingAppKeyException`, even when the
test excluded `EncryptCookies`; that attempt was not part of the passing check.

## Docket CLI evidence

- Used `project add --path`, `create`, `requirement add`, `plan add`,
  `plan status`, `branch link`, and `document save` in a fresh workspace.
  After setting the plan to `in_progress`, `resume` returned the saved
  `validation/status-route` association and `next_action.kind: continue_plan`.
  The initial title-only `requirement add` was rejected for a blank body;
  retrying with `--body` succeeded.
- `git status PROJECT_ID` reported `profile: laravel`,
  `laravel_confidence: detected`, and signals
  `composer.json requires laravel/framework`, `artisan`, `app`, `routes`, and
  `database`. The clean observation had `dirty: false` and no changes. The
  final dirty observation matched `git --no-optional-locks status --short`:

  | Docket status | Path | Category |
  | --- | --- | --- |
  | `.M` | `bootstrap/app.php` | `code` |
  | `??` | `routes/status.php` | `routes` |
  | `??` | `tests/Feature/StatusEndpointTest.php` | `tests` |

  The Laravel Git index's SHA-256
  (`d933fafd2dad868d0a8a7ec11dceaf96e7e588f538bd5010f49022b703a60ba6`)
  and modification time (`2026-12-29 14:23:29.704498723 +0200`) did not
  change across either Docket status call.
- Saved both test outcomes in note revision 2 and moved the plan step to
  `done`. `resume` kept the branch association, returned no remaining steps,
  and set `next_action` to `null`. This was task progress, not a verification
  record.
- `evidence list DOCKET_ID` returned `[]`. The CLI's `evidence add` takes a
  commit ID; the only commit here is upstream and does not contain the change.
  `mr draft DOCKET_ID --markdown` showed the recorded branch, an unknown
  current target, and no verification record for the requirement.
  `standup DOCKET_ID --from 2026-12-29 --to 2026-12-30 --markdown` showed
  the note and plan activity and stated that activity does not establish that
  tests ran or passed. Neither draft was published.

This checks local CLI workflow, Git detection and classification, and the
distinction between a dirty-tree test result and commit-scoped verification.
It does not validate a fully passing key-enabled suite, a live HTTP deployment,
commit-scoped evidence creation or restore, desktop, Jira, Codex, packaged
installation, or the generic profile. No fixture was used as Laravel evidence.
