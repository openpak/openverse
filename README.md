# OpenVerse

OpenPak's community space (verse.openpak.org): posts, drawings and conversations about the games you play. This repository is the web app: Go, `html/template`, the shared Open-site shell (the same one as OpenKart and OpenSplat), and sign-in through openpak.org single sign-on. Standard library only.

AGPL-3.0-only. See `NOTICE` for the credit to Pretendo Network's Juxtaposition, whose miiverse-api still stores the data and serves the Wii U and 3DS consoles in this first step.

- `docs/architecture.md`: how it is built, where the data lives, how the storage swap works.
- `docs/endpoints.md`: every miiverse-api endpoint the web app uses.

The account menu, posts and profiles use your OpenPak avatar after you visit while signed in. Change it in your OpenPak account settings. Images may be cached for five minutes. The verified Pakka account uses the jade Relay mascot from the Mii CDN with a versioned image URL.

## Run it

Fixture data, no accounts, no network:

```sh
OPENVERSE_DEMO=1 OPENVERSE_SESSION_KEY=$(head -c 24 /dev/urandom | base64) OPENVERSE_ADDR=127.0.0.1:20195 go run ./cmd/openverse
```

Then open http://127.0.0.1:20195 and press Sign in (it signs in a made-up person; add `&as=new` to `/auth/login` to see the first-visit welcome page).

Against a real miiverse-api, copy `example.env`. The API needs `PN_MIIVERSE_API_WEB_KEY` set (the bridge answers 404 without it) and must be reachable on the private network only.

```sh
go vet ./... && go test ./...
```

### OpenPak compatibility pilot

Signed-in players on writable community pages can open the OpenPak
Community results form. Only the community ID is included in the link.
The website authenticates the player and resolves supported catalogue
games and devices. If no game matches, choose one manually. Deploy the
matching website pilot before enabling this build. OpenVerse stores no votes.

Community event links open a new, unsent post. The composer accepts only
a matching game and a numeric public cup or rotation reference. It builds
the OpenKart link or OpenSplat schedule and UTC start locally. Sign-in,
posting restrictions and the spoiler option still apply. The user can edit
or discard the draft before sending. Splatoon 3 rotations open
`https://splat.openpak.org/splatoon3`. Both sign-in and first-visit rules
preserve the game and reference.

Signed-in web requests to `/new` and web form submissions refresh the
viewer through `GET /self`, even inside the 20-second browsing cache.
The handlers share that request's access decision. A failed or mismatched
lookup drops the previous grant, disables writing and preserves a known
parental block. Run `go test ./internal/web -run 'TestCalendar|TestExpiredViewer'`
for the account callback, rules, draft, public thread and revocation tests.
These tests use an isolated store and a local account service fixture.

During an invitation-only pilot, set COMMUNITY_ACCOUNT_IDS to the same
comma-separated OpenPak account UUIDs as the account website. Only signed-in
invited players with write access see the game report shortcut. For open
Community enrollment, set COMMUNITY_OPEN_ENROLLMENT=1 so signed-in writable
accounts see the shortcut without an explicit allowlist. The website
independently checks access on every report.

The native Community integration uses POST /internal/community/verse from
the authenticated account website. Configure COMMUNITY_VERSE_KEY on both
services and either match their COMMUNITY_ACCOUNT_IDS lists or enable open
enrollment (`COMMUNITY_OPEN_ENROLLMENT=1` on OpenVerse, or forwarded by the
authenticated website via `X-Community-Enroll: member`). The private endpoint
resolves the same identity as sign-in and checks access and posting rules.
Fresh and popular feeds, threads, text posts and replies use the OpenVerse
store.

The Community bridge can resolve a visible post's linked author for an authenticated website profile projection. The profile action requires the projection header and a post in the requested game. It uses the SSO or native account binding and never matches display names. Keep the bridge private and use the website's filtered player card for clients.

The cards-v2 projection supplies private per-post bindings to the website only. The website resolves console authors through active Wii U links and web authors through their sign-in bindings. Clients receive verified handles. Official posts have a service card.

### Video clips

Set OPENVERSE_CLIP_DIR to a persistent, writable directory outside the web root and install ffmpeg and ffprobe (included in the container). Without this setting video uploads are disabled. Mount the directory for UID 65532 and back it up with post data. Run a single writer. The pilot admits up to 512 clips and processes one upload at a time. Monitor storage and clean up stale upload directories while stopped. Deleting through OpenVerse removes the corresponding file. External removals and parent deletions restrict playback but can leave orphaned files.

Public posts and replies accept one captioned MP4 up to 16 MiB and 60 seconds with H.264 up to 1080p and optional AAC. The service remuxes the selected tracks. Legacy consoles receive the caption. Run go test ./... with FFmpeg including libx264 to exercise the media test.

The same directory and 512-file limit cover GIF, PNG and JPEG attachments up to 8 MiB. OpenVerse re-encodes images and bounds the frame count and total canvas pixels before decoding GIFs. Link cards use the first eligible HTTP or HTTPS URL without fetching the destination.

OpenVerse hearts are shared between the app and website. The app picker and OpenVerse website share up to 20 additional distinct emoji per post or reply. The heart still uses the console Yeah count. Deploy OpenVerse first with OPENVERSE_DATABASE_URL and COMMUNITY_VERSE_KEY. Startup creates openverse_reactions. Configure COMMUNITY_VERSE_URL and the matching key on the website for account erasure before upgrading clients. Eligible readers can add or remove a heart independently of posting permission. Read-only feeds in the app only offer a discussion link when replies already exist.

Official announcements can include a discussion link for other distribution channels. The web and native feeds omit that footer only when it links to the same post. Stored messages and links to other posts remain intact.

### Native author deletion

The cards-v2 projection exposes canDelete for a writable community and the resolved author of a nonofficial post or reply. The delete action requires the same internal key and account allowlist, verifies the post belongs to the requested community and the resolved viewer, and uses the existing store delete operation. Elevated roles do not grant deletion of other authors here. The service removes local media and clears emoji for the post or thread. Deploy before enabling the website action. No new configuration is needed.

## Public read-only JSON API

OpenVerse serves a read-only JSON API under `/api/v1/` for third-party clients, applets, and companion tools:

- `GET /api/v1/communities` — list and filter communities (`q`, `console`, `kind=all|games|rooms`, `include_members`, `limit`, `offset`), CORS enabled.
- `GET /api/v1/communities/{id}` — single community metadata, stats, franchise members, and sub-communities, CORS enabled.
- `GET /api/v1/communities/{id}/posts` — community posts (`sort=fresh|popular`, optional `game` for franchise families, `limit`, `offset`), CORS enabled.
- `GET /api/v1/posts/{id}` — single public post with reaction counts and media URLs, CORS enabled.
- `GET /api/v1/posts/{id}/replies` — replies to a post (`sort=oldest|newest`), CORS enabled.
- `GET /api/v1/users/{id}` and `GET /api/v1/users/{id}/posts` — public user profile and posts (respects private profile visibility), CORS enabled.
- `GET /api/v1/feed` — personalized (`scope=following`) or global (`scope=everyone`) feed for a signed-in `openverse_session` browser cookie (`401` when signed out; no wildcard CORS).

## Private OpenVerse reports

Native cards advertise `canReport` for eligible non-authors. The report action checks the signed viewer, destination, parent of a reply, web reason code and optional 280-character note before calling ReportPost. Review cases in the existing OpenVerse report queue.
