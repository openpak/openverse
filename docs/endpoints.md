# miiverse-api endpoints used

Every call goes to `{OPENVERSE_API_URL}/internal/v1/web/api/v1/...` (the web bridge in `apps/miiverse-api/src/services/web-bridge`) with `X-Internal-Key` and, for a signed-in person, `X-Trusted-Pid`. The bridge forwards to the same internal API the Juxtaposition UI uses over gRPC; the contract is `apps/miiverse-api/internal.openapi.json`. Pictures are read from `{OPENVERSE_API_URL}/cdn/<key>` (no key needed; the web app only proxies `paintings/ screenshots/ icons/ headers/ mii/`).

| Page or action | Call | Notes |
| --- | --- | --- |
| Sign-in | `POST /sso/resolve` `{accountId, displayName, wiiuPid}` | finds or creates the person; answers `pid` and `rulesAccepted` |
| Welcome, Accept | `POST /sso/accept-rules` | |
| Signed-in checks | `GET /self` | `readOnly` (supervised), moderator, followed communities and people |
| Notification count | `GET /self/notifications` | `unreadNotifications` |
| Communities | `GET /communities?category=listed&limit=` | |
| Community page | `GET /communities/{id}`, `GET /communities/{id}/stats` | post count from `totalPosts` |
| Community posts | `GET /communities/{id}/feed/fresh` or `/feed/popular` | |
| Follow a community | `POST` or `DELETE /communities/{id}/followers/@me` | |
| Feed | `GET /activity-feed/following` or `/activity-feed/fresh` | |
| Activity | `GET /activity?scope=` | |
| Post | `GET /posts/{id}` | `null` or 404 means missing |
| Replies | `GET /posts?parent_id=&include_replies=true&sort=oldest\|newest` | |
| New post | `POST /communities/{id}/posts` | `{body, feelingId, isSpoiler, isAppJumpable, painting:{file,isBmp}}` |
| Reply | `POST /posts/{id}/replies` | same body |
| Yeah | `POST /posts/{id}/empathies` `{action: add\|remove}` | |
| Delete | `DELETE /posts/{id}` | |
| Report | `POST /posts/{id}/report` `{reasonId, message}` | |
| Profile | `GET /users/{id}/profile`, `GET /users/{id}/posts` | |
| Follow a person | `POST` or `DELETE /users/{id}/followers/@me` | |
| Notifications | `GET /notifications?markAsRead=true` | reading the page marks them read |
| Settings | `GET` and `POST /users/@me/settings`, `GET` and `POST /activity/settings` | the user settings call replaces everything, so the web app reads first and sends the fields it does not edit back unchanged |

| Profile tabs | `GET /posts?empathy_by=`, `/users/{id}/following` (+ `/followed-communities`), `/followers`, `/friends`, `/users/{id}/activity` | |
| Topic, related | `GET /posts?topic_tag=`, `GET /communities?category=sub&parent_id=` | |
| Spoiler mark | `POST /posts/{id}/edit/spoiler` `{is_spoiler}` | own posts |
| Remove an activity post | `DELETE /activity/{id}` | |
| Data download | `POST /self/export` | |
| Linked devices | `POST /device-links/list`, `POST /device-links/revoke` | the codes themselves are in Postgres (`ui_kv`), `internal/linkcodes`, `internal/pgkv` |

Never used: `/admin/*` (the bridge refuses it; moderation stays in the Juxtaposition UI, reached through `/admin` here), console routes, onboarding.

## What was added to the miiverse-api

One thing: `services/web-bridge` (`PN_MIIVERSE_API_WEB_KEY`). With no key it answers 404; a request that came through the public proxy (`X-Forwarded-For`) answers 404; a wrong key answers 401. It forwards only `/api/v1/` paths (never `/api/v1/admin/`) and only the `x-trusted-pid` header, so a caller cannot send a console or OAuth token through it. `dispatchInternal` in `services/internal/server.ts` is the function both the gRPC door and the bridge use.

## Known gaps in this step

- Communities in the list have no post count: the list endpoint does not send one, and asking `/stats` for every tile would be one call each. Tiles show followers; the community page shows the post count.
- OpenVerse serves OpenPak pictures at `/avatars/{id}` using the OpenVerse number. The server fetches the 256px PNG from the configured OpenPak website. People without a known account keep their Mii or initial. Console images are unchanged.
- Console drawings and web drawings share the stored format, but no console has been used to check a web drawing yet (the whole stack is untested on hardware; see the rebuild plan).

### Video

The new post and reply forms accept multipart data with a video file and body caption. GET /posts/{id}/video supports byte ranges and checks the public post and parent on every request. Native cards contain a video boolean. The internal signed bridge also accepts video/mp4 with the normal post or reply JSON in X-OpenVerse-Post (padded URL-safe Base64).

The same upload flow accepts image/gif, image/jpeg and image/png up to 8 MiB. Native cards expose an attachment boolean for these images. GET /posts/{id}/media checks visibility before serving a re-encoded image.

For the native bridge, yeah and unyeah set or clear the viewer's heart on the specified post or reply. The result uses the ordinary posts array with yeahs and yeahed. Check canReact independently of writable.
