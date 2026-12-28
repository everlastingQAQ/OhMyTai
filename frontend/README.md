# OhMyTai frontend

The pages of the OhMyTai window. 概览 answers how long, when and on what: for a day, a week, a month or a year. Everything on it leads on: a category narrows all of it, an hour tells its apps, a bar or a square opens its day or month, and an app its own page, where it can get another category or name and need not be recorded any more. 应用 lists the categories, which are the user's to add, name, colour and remove, and beside them the apps in one of them, in all, or those that are not recorded. 设置 holds the little there is to set, and how the window looks. These two exist in the desktop window only, as does the first run, where the user decides what may be recorded.

There are no explanations on the pages: names, numbers and what a thing leads to have to be enough. Only the first run and the question before more is recorded say more, because the user agrees to it. Nothing that matters stands at the foot of a page, menus have the look of the page and not of the system, and messages are one short line.

Static TypeScript with no runtime dependencies, framework or bundler. `tsc` compiles `src/` to ES modules in `dist/`. Nothing is loaded from the network.

## Commands

Requires Node ≥ 22.18. Run `npm ci` once.

| | |
|---|---|
| `npm run typecheck` | `tsc --noEmit` over src, tests and scripts |
| `npm test` | unit tests (`node --test`, type stripping) |
| `npm run build` | `dist/` |
| `npm start` | build, then serve `dist/` on 127.0.0.1:5173 |
| `npm run check-sample -- [--v2] <file.json \| dir>…` | validate and reconcile V1 or V2 day files with the app's own parser; a directory means its `*YYYY-MM-DD.json` files; `--v2` refuses anything but V2 |
| `npm run e2e -- --out <dir> [--part <names>] [--only <text>] [--jobs <n>] [--samples <dir>]` | browser checks of 概览 and the pages of single apps, plus screenshots, several at a time (Chromium from `CHROME_PATH` or the Playwright cache). They are in `scripts/e2e/`: `pages`, `light`, `days`, `v2` and `spans`; `--part` runs only some of these, so that several runs can go on side by side, and `--only` the checks whose name contains the text |
| `node scripts/desktop-e2e.mjs`, `node scripts/preferences-e2e.mjs` | the whole window against the real background, see below |
| `node scripts/edits-e2e.mjs` | correcting recorded time in 时间轴, against the real background (`--bridge` and `--out` as for the two above) |
| `node scripts/suggest-e2e.mjs` | suggested categories on 应用, against the real background (`--bridge` and `--out` likewise) |
| `node scripts/sky.mjs` | draws the clouds and stars in `src/sky/` anew |

`scripts/serve.mjs` is a read-only preview server for `dist/`. It has no data API.

## Look

Every page lies in the light outside. `src/ui/light.ts` tells it from the clock and the season: one family of colours from top to foot, pale blue by day, deep blue from sunset to sunrise, and stars once the last glow is gone. In a chart of a day, a week, a month or a year time runs from left to right, and the sun or the moon, as it stands that night, hangs over the present; by day the page around it is a little warmer the lower the sun. The title bar is told the colour at the top of the page at every change and continues it (`desktop/internal/ui/light.go`). Everything is drawn for both: the classes `light` and `dark` on `<html>` choose the inks, tints and category colours. Whatever the light, dates and hours are those of the data.

All of that is as long as the user leaves it so. In 设置 the window can also be light and dark as Windows is, or always the one, and either gets a colour of its own: one of eight, or any hue, paler or richer. The colours are written down once, for lake blue; `src/ui/tint.ts` turns them to another hue in OKLCH, where a colour keeps its lightness, so whatever can be read stays readable, and dawn and dusk keep their pink. `src/ui/light.ts` puts them on `<html>`, `styles.css` derives the rest. The choice stands in the address as `?look=<mode>.<hue>-<richness>.<hue>-<richness>`, by day and by night, where the window process puts it before the page is loaded; nothing is stored in the page.

One colour, lake blue unless the user likes another, marks what is chosen or can be pressed. The colours of the categories (`--c-…`) do not follow it. Large numbers and names use a rounded face (`src/fonts/`, two subsets of Resource Han Rounded under the OFL, cut by `scripts/fonts.py`; a missing character falls back to the text font). Everything else uses the Windows text fonts. Colours, sizes and the parts both kinds of pages share are in `src/styles.css`; `src/desktop/desktop.css` holds what only the desktop window needs.

The window scrolls as a whole, the bar and the sky with it: `#root` is what scrolls, never a part of a page. Only the list in a dialog has a scrollbar of its own.

## Ways

The browser's history is the way back (`src/ui/trail.ts`). Opening a page adds an entry; another span, date, category or hour on it only changes the present one. An entry leads to the page as it was left: what was picked, how far it was scrolled, where the focus was. 概览 pressed from another page leads to 概览 as it was left, and pressed there, to today. Addresses are `#/day/<date>`, `#/week`, `#/month`, `#/year`, each with a date when it is not the present one, `#/apps` and `#/settings`. The page of an app says `#/app/<span>` and never which app; opened without that memory it leads to 概览 with the same span. `Alt` with an arrow goes back and forward; the page does that itself, since Wails switches the browser's own keys off.

## Desktop window

The Windows entry point is `desktop.html`. The shell in `src/desktop/` keeps one top bar for all pages, shows lines about the background under it, and below them the page its phase allows. It reads the host's version 2 settings and V2 day snapshots. The first page asks for explicit consent. Automatic mode accepts an empty registry. Upgraded users retain their selected scope, and more is recorded only after they agree to that as well.

- **A setting on screen is what holds, or what was just asked for.** While a change is on its way it shows, and nothing can be touched. `registry.ts` drops its copy before every read and write, and takes a new one only from an answer that adds up and is at least as new as the last accepted write. A write whose answer got lost is not sent again; the page says so and shows what holds.
- **A category belongs to the app, for all of its time.** Days and sums come with the word that was stored when an app was used. Before they are shown, `src/data/categories.ts` puts each app under the category it is in now, and only what no app of the settings accounts for keeps its word. So a new category, or an app in another one, counts for the whole past, and nothing in the database changes. What is in none shows as 未分类.
- **The page stays while settings are applied.** The background closes and opens its database for every change but those of categories. That usually passes in a blink, so nothing is redrawn; when it takes longer than 0.7 s a line says so.
- **New data never interrupts.** The background stores a batch every 15 s and the page follows. It waits while a menu is open or a button is held down. 应用 reads the times of the last seven days at most twice a minute, writes them and new icons into the rows that are there, and keeps the rows in their order until the page is opened again.
- App lists are read only when the user picks a source. Icons and helper names are asked for only while recording, only for apps that may be recorded, at most eight at a time, and stay in memory.

To exercise the desktop window with fictional inputs on Linux, run the following from the repository root (or an extracted source ZIP) using Chromium from the Playwright cache or `CHROME_PATH`. Each scene of a script runs on its own disposable profile under the temporary directory.

```bash
(cd desktop && go build -tags devbridge -o ../test-bridge ./cmd/devbridge)
(cd frontend && npm run build)
(cd frontend && node scripts/desktop-e2e.mjs --bridge ../test-bridge --out ../browser)
(cd frontend && node scripts/preferences-e2e.mjs --bridge ../test-bridge --out ../fences)
(cd frontend && npm run check-sample -- --v2 ../browser/v2)
```

The bridge uses synthetic focus and a runtime shim. Windows process evidence, file selection, WebView2, the title bar and tray behaviour need separate testing.

## Data source

The view depends only on `DaySource` (`src/data/source.ts`). `readDay(date)` returns one civil date as Go's `encoding/json` output, in one of two formats checked by `src/data/contract.ts` (the app and `check-sample` share it):

- **V1** is a bare `activity.DaySnapshot`. `null` (a 404 for files) means no data for that date. The sum of `HourlySeconds` is checked, not each hour. Whether an interval belongs to a site or to its app is decided in `src/data/target.ts`. Day bounds and the clock come from the viewer's zone where the data says nothing.
- **V2** wraps the snapshot with `Version`, `Targets`, `Keys` and `Zone`. A V2 host answers every date with a complete V2 day, an empty day included; `null` is a failed read. Each hour of `HourlySeconds` is checked against the Timeline. Ownership and tie order come only from Go (`Keys` into `Targets`, whose order breaks ties); the frontend never decides them. The day's bounds, clock, ticks and "now" come from `Zone`.

Both: shape, reason codes and Go's app/domain name rules; every Timeline identity inside a counted Detail; total, categories and both rankings equal to the Timeline (no extra, missing, duplicate or renamed entries). A day that fails says 没读出来, without echoing its values. The pages count from the Timeline, which this check has found equal to the data's own totals and rankings. `npm run check-sample -- <file>...` prints every disagreement through the same check, names files by position and shows only validated values and fixed diagnostics; it exits non-zero on unreadable files, broken JSON, an invalid date or any disagreement, and a file named `…YYYY-MM-DD.json` must hold that date. Static files (`?data=`) have no `today()`: which date is today, and the bounds of dates without a file, follow the viewer's zone; a V2 file still uses its own `Zone` for its day. The frontend groups the data for display: hours, and the timeline's stretches, which neither a break nor another app ends that lasts less than five minutes (`src/data/stretch.ts`).

### Sums of many days

Anything longer than a day needs of each day only its stretches of use and its seconds by target, category and hour. A source can give those for many days at once with `readSums(from, to)`; the desktop's background answers `days.read` (`desktop/internal/supervisor/sums.go`). It goes from the newest day back and may stop early: `from` in its answer says how far it got, and the page asks for the rest. For any other source `src/data/sums.ts` reads day after day and adds up each one by the same rules, which `scripts/desktop-e2e.mjs` compares on the real background. Sums are kept by date; a day that changes is asked for again while its old numbers stay on the page. Sites always count on their own here.

Weeks begin on Monday, a year on 1 January. A day, a week, a month or a year is compared with the one before it if that was recorded from its beginning, a running one only up to the same moment, and a difference under five minutes goes without a word. Two uses less than five minutes apart are one stretch. The squares are always half a year up to the present week, or up to the end of what is looked at when that is further back.

| URL | Source |
|---|---|
| `/` | none: 还没有连接数据, nothing claims to be recording |
| `/?demo` | synthetic sample (`src/demo/`), labelled 示例数据 |
| `/?demo&v=2&zone=<IANA>` | the same sample from a dynamic V2 host in that zone (default Asia/Shanghai); `&now` is read in that zone |
| `/?data=<same-origin dir>` | `<dir>/<YYYY-MM-DD>.json` files, V1 or V2 each; 404 means no data |
| `/?data=<dir>&v=2` | every file must be V2; a missing or V1 file is a failed read |

`&now=YYYY-MM-DDTHH:MM` freezes the viewing time, and `&first=YYYY-MM-DD` sets the earliest date the pages offer (turning, squares, addresses); it filters nothing in the data. Both work only in demo/data mode. `&delay=<ms>` simulates latency in demo mode; `&days=<n>` sets how many days the V1 sample reaches back (14 unless given). `&look=` is the look chosen, as above, for example `day.350-100.265-100`.

### V1 and V2

A file or answer is V2 when its root has any of `Version`, `Snapshot`, `Targets`, `Keys`, `Zone` (any letter case); it is then checked as a whole V2 day and never read as V1. Go decides V2 ownership (`Keys`), tie order (`Targets` position) and the day's clock (`Zone`); the page reads them and never decides them. V1 keeps its rules (`src/data/target.ts`, the viewer's zone where the data says nothing). `check-sample` shows the difference: `#3: … v2 zone=2` per V2 file and `v2=<n>` in the summary.

Refused V2, as printed (fixed category and position only):

```
#1: REJECTED $.Version: missing            (V2 fields without Version, or --v2 on a V1 file)
#1: REJECTED $.Version: unsupported version
#1: REJECTED $: unexpected field           (V2 with V1 fields at the root)
#1: REJECTED $.Keys.Unified[0]: index out of range
  MISMATCH $.Keys.Unified[0]: not this entry's app or site
  MISMATCH $.Snapshot.Unified.Ranking[1]: order differs from Targets
  MISMATCH $.Snapshot.Unified.HourlySeconds[9]: does not match Timeline
  MISMATCH $.Zone: does not cover exactly the Details
```

Switching back: a host that stops declaring `version: 2` and answers V1 gets the V1 path; files are read per file. Nothing falls back on its own after a failed V2 check.

`startPage` in `src/page.ts` puts these pages under a bar of their own; that is all the static page does. A desktop host imports `app.js`, calls `mount(element, { source })` with its own `DaySource` and keeps the bar and its other pages itself, as `src/desktop/shell.ts` does. It can also pass `book` (the categories, and the icons and rules of the apps shown, `AppBook` in `src/ui/state.ts`), `onPage` (which page is shown) and `memory` (how pages were left, handed from one mount to the next). Nothing is read or drawn before the first of `show()`, `home()` and `open(name)`, and none after `sleep()`. Whole days are read only where the page needs them: a day and the one before it, the present one of a longer span and the one its comparison ends in, and the days of a week for a picked category or app. It should also give `today(nowMs)`: the civil date of that instant in the zone `readDay` uses, so the offered dates, "today" and the data follow one zone rule. Each read remembers where `today()` puts that day's start and end; on refresh, return to the page or history navigation, a day whose bounds moved (the host changed zone, even on the same date) is dropped with any read in flight and read again if visible. Days whose bounds did not move are not read again; a refresh reads today, and at midnight the finished day once more. Sources without `today` (static files, older hosts) use the viewer's zone; the demo states it explicitly. Days the source returns as `null` still take their bounds from the viewer's zone. A V2 host declares `version: 2`: every answer is then a complete V2 day, an empty day included (`null` is a failed read). Its days carry their own Zone, so `today()` is never bisected: one `today()` call per refresh, however many days are cached. It should also give `zoneRules()`, a marker compared with `===` that changes whenever the host switches zone rules, even when today, the day bounds and the zone name stay; a change drops every cached day and read in flight and reads the shown days again. It can add an optional `capture` (`state`, `setPaused`). Until a host provides `capture`, pause is shown as unavailable.

## Layout

```
src/data/     contract (wire format), time, model (one day), hours, stretches, targets, categories, source; sums of days, and what they add up to (stats)
src/ui/       DOM views: 概览 and the page of an app (pages) with their chart, lists, squares and hours (habits); bar, menus, sky (scene), light and its colours (tint), history (trail)
src/app.ts    those two pages: state, loading, addresses, events
src/page.ts   the same with a bar, without a desktop
src/capture.ts  recording state and the pause button, for every page
src/desktop/  the window: host adapter, shell, settings copy (registry), what is known of the apps (book), 应用, 设置 with 外观 (looks), first run, what can be done with an app or a category (deeds)
src/demo/     synthetic data, demo and tests only
scripts/      build, preview server, browser suites (lab.mjs is what they share, e2e/ the checks of the pages)
test/         unit tests, JSON fixtures (fictional apps, example.* domains) and the made-up hosts of the browser checks (harness/)
```

App names and domains are rendered only as text nodes. Control and bidi characters are removed, and long names are truncated. A CSP in `index.html` and `desktop.html` restricts scripts, styles, fonts and fetches to the same origin. The URL and browser history carry only dates, never app or domain names.
