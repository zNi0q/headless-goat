<p align="center">
  <img src="assets/banner.webp" alt="headless goat: tests every app you build. No browser required." width="100%">
</p>

# headless goat

A headless tester for the apps you build, in about 15 MB. It is Go's HTTP client plus an HTML DOM (`golang.org/x/net/html`), its own CSS selector engine and plain HTML form handling. There is no browser and no renderer. When a test asks for it, goat also runs the page's JavaScript on [goja](https://github.com/dop251/goja), a JS engine written in Go, against that same DOM (about 40 MB for a Next.js page).

```sh
go install github.com/zNi0q/headless-goat/cmd/goat@latest   # → ~/go/bin/goat
cd ~/some-project && goat init http://localhost:5173
goat                                      # run the project's .goat/ tests (from any subdirectory)
goat .goat/home.goat                      # one file
goat -base https://staging.example.com    # override the config
```

Each `.goat` file is one session (its own cookies). Steps run in order and the file stops at the first failure. Exit code is 1 if any file fails.

## Projects

`goat init` creates `.goat/config` and a starter `smoke.goat`. goat finds the nearest `.goat/` from the current directory, the way git finds `.git/`.

```
base    http://localhost:3000
timeout 15s
issues  owner/repo     # set by init from the git remote; delete to keep failures local
```

## Reporting

GitHub issues go through your logged-in `gh` CLI, so goat never sees a token. An issue whose title is already open is never filed twice.

| What happened | Where it goes |
|---|---|
| A test fails (status, text, broken link…) | issue in the project's `issues` repo |
| The server or network can't be reached | nothing filed, since it isn't a site bug |
| goat crashes | `[goat] crash:` issue in zNi0q/headless-goat-issues, with the stack trace |
| A test uses a command goat doesn't have (`hover nav`) | `[goat] request:` issue in zNi0q/headless-goat-issues |
| A typo (`vist /`) | nothing filed; goat prints "did you mean visit?" |
| `goat bug "…"` / `goat request "…"` | filed by hand in zNi0q/headless-goat-issues |

Output is colored on a terminal (green ✓, red ✗, broken status codes in red); set `NO_COLOR=1` to turn it off. Values in `fill` steps are shown as `"•••"` in issues. `-dry` prints what would be filed and `-no-issues` files nothing.

## Commands

```
visit /path                     load a page (relative to -base, including its sub-path)
click "Sign in"                 link or button by its text (exact match first, then substring)
click nav a.cta                 ...or by selector
fill input[name=email] "a@b.c"  set a field; checkbox/radio take "on"/"off", select takes value or text
submit [selector]               submit a form (default: the form of the last filled field, or the only form)

expect status 200
expect url /dashboard           path, path?query, or a full URL
expect title "Home"             substring
expect text "Welcome"           visible text, scripts and styles excluded
expect no text "Error"
expect element header nav
expect no element .error
expect count ul.list > li 3
expect meta description ["substring"]   name= or property=, e.g. og:title
expect links ok                 every same-origin <a href> answers < 400
expect assets ok                scripts, styles, icons, preloads, images, media all load
expect time < 500ms             time to download the HTML
expect weight < 2MB             HTML + assets, uncompressed
expect requests < 40            1 + number of assets
```

Selectors: `tag`, `#id`, `.class`, `[attr]`, `[attr=v]`, `[attr*=v]`, `[attr^=v]`, `[attr$=v]`, `[attr~=v]`, descendant (space), child (`>`) and `,`.

## JavaScript

JS is off by default, so goat tests what the server sends. It turns on for a test file that uses `expect no js errors`, for every test with `js on` in `.goat/config`, or with the `-js` flag. When it's on, page scripts run in order, scripts and stylesheets they add get loaded, timers run on a virtual clock that skips ahead (up to 5 s of page time), and goat's checks see the DOM as the scripts left it.

```
expect no js errors             uncaught errors, console.error and unhandled promise rejections
```

The DOM so far: nodes and elements, attributes, `dataset`, `classList`, `innerHTML`, `querySelector(All)`, events with capture and bubbling, `click()`, `document.currentScript`, `readyState` with `DOMContentLoaded` and `load`, timers, `requestAnimationFrame`, `URL`, `URLSearchParams` and `location`.

When page JS fails because goat lacks a browser API (say `element.style` or `IntersectionObserver`), goat says so. It files a `[goat] request: js …` issue for goat instead of a bug against your site.

## What it cannot see

- No layout or rendering: no screenshots or CSS checks, and an app that needs a browser API goat doesn't have yet stops there (see above).
- Without JS on, content that only appears after scripts run is invisible, and `onClick` buttons can't be clicked. goat says "needs JS" instead of pretending.
- `weight` counts uncompressed bytes. Links to other sites aren't checked.

## Layout

```
cmd/goat/           the CLI: commands, flags, running test files, what gets filed where
internal/browser/   the engine: HTTP, cookies, forms, checks, page JS (js.go + dom.js)
internal/dom/       HTML helpers and the CSS selector engine
internal/script/    the .goat test language
internal/project/   finding .goat/ and reading its config
internal/report/    GitHub issues through gh, redaction, "did you mean"
internal/term/      terminal colors
internal/testsite/  fixtures shared by the tests
```

## Credits

Banner photos from Pexels: the goat by [JASON](https://www.pexels.com/@jason-559638597/) ([White Goat with Horns](https://www.pexels.com/photo/white-goat-with-horns-16776577/)) and the meadow by [Johannes Plenio](https://www.pexels.com/@jplenio/) ([Green Grass With Bokeh Lights](https://www.pexels.com/photo/green-grass-with-bokeh-lights-2957860/)).
