# kenrei 研究

> Write a sentence. Kenrei suggests a citation. 

A local, LLM-free claim library: annotate papers with the claims they support, then search those claims while writing.

**Write the sentence, find the citation.**

Unlike traditional citation managers that organise *papers*, kenrei organises *claims*: the things papers let you say. A claim can rest on say five papers and one paper can support twenty claims, and as you write, each paper suggested is labelled **supports**, **partially supports**, **contradicts** or **neutral**, with how sure that is.


## Install

```
pip install kenrei
kenrei
```

The first `kenrei` run downloads the binary for your system from the matching release, checks it against `SHA256SUMS`, keeps it and starts it. Or download it yourself:

Download the binary for your system from [Releases](https://github.com/ShashankRaoCoding/kenrei/releases): `windows` (`.exe`), `darwin` (macOS) or `linux`, and `amd64` (Intel/AMD) or `arm64` (Apple Silicon, ARM). Then run it.

- **Windows:** double-click the `.exe`. If SmartScreen warns, choose **More info → Run anyway**.
- **macOS:** `chmod +x kenrei_*_darwin_*`, then `xattr -d com.apple.quarantine kenrei_*_darwin_*` so Gatekeeper lets the unsigned binary run.
- **Linux:** `chmod +x kenrei_*_linux_*`.

`SHA256SUMS` in each release lets you check the download.

## Build

```sh
go mod tidy          # first time: fetches modernc.org/sqlite (pure Go, no cgo)
go build
./kenrei --open      # serves http://127.0.0.1:8406 and opens it
```

It's one binary. htmx and Pico CSS are embedded, so it runs offline. Installing tenbin (below) downloads it once. After that only three features go online, and only when you use them: adding a paper from a link, looking for evidence against a claim, and counting keywords in PubMed. All three share one PubMed client and keep together within NCBI's rate limit (3 requests a second, or 10 with an API key). NCBI asks heavy users for an email and a key: set `$NCBI_EMAIL` and `$NCBI_API_KEY`. The whole library is one SQLite file: `--db FILE`, else `$KENREI_DB`, else `./kenrei.db`.

## Use

1. **Import papers.** In Mendeley, export your library as BibTeX, then use **Import** in the UI or run `kenrei import library.bib`. Importing again updates papers by citekey. A DOI that already exists under a different citekey is reported and left alone.
   **Or add one paper from a link.** On **Papers** (or `/papers/new`), paste a DOI or a link and press **Add**. kenrei fills in title, authors, year and journal so you can check them, then **Add paper, then a claim** takes you straight to writing claims. It understands:
   - DOIs, typed or as doi.org links, and publisher pages with the DOI in the address (bioRxiv/medRxiv, Wiley, Springer, PLOS, Frontiers, Science, PNAS, Taylor & Francis, nature.com…)
   - arXiv links and IDs, PubMed links and PMIDs, PMC links and PMCIDs, Europe PMC links
   - any other article page that carries the standard `citation_*` meta tags (most journals). Some publishers block programs from reading their pages; paste the DOI instead.

   Metadata comes from doi.org (Crossref, DataCite), or NCBI for PubMed and PMC. The citekey is made the way Mendeley Desktop makes them (`Smith2020`, then `Smith2020a`), so it often matches the key Mendeley will give the paper; you can change it before saving. A DOI that is already in the library is never added twice. From a terminal: `kenrei add <link>…` (`--dry-run` to preview, `--key` to choose the citekey).

   **Or add the paper you're reading.** On **Papers**, drag **+ kenrei** to your bookmarks bar. On a paper's page, click it: kenrei opens with the details filled in, ready to check and add, the way Mendeley's Web Importer does but with no browser extension. It reads the citation tags of the page you already have open, so it also works on journals that block programs and with your institution's login. If the page has no tags, kenrei falls back to looking up its address.

   If Mendeley later exports the same paper under a different citekey, `import` reports it as a DOI clash and leaves both as they are.
2. **Add claims while reading.** On **Add claim**, pick a paper, write the claim in your own words, and set the page, tags and an optional quote. There is no link type to choose: whether the paper supports a sentence is judged when you write the sentence. As you type, similar claims already in the library appear. If one says the same thing, click **Link paper here** to add the paper to that claim instead of creating a duplicate.
3. **Write in kenrei.** **Write** holds your drafts: Markdown that styles itself as you type (`# headings`, `**bold**`, `*italics*`, `> quotes`), with the markup reappearing wherever the cursor is.
   - Cite with Pandoc-style keys, `[@Smith2020]` or `[@Smith2020; @Doe2019]` (type `[@` for completion). They show as *(Smith et al., 2020; Doe, 2019)*; click one to jump to it in the reference list, and ↩ there to jump back.
   - Finish a sentence and the closest claims appear beside it, each paper labelled *supports*, *partially supports*, *contradicts* or *neutral* with a percentage (see [Labels](#labels-supports-partially-supports-contradicts-neutral)). Click a paper to cite it: the citation goes before the full stop, or joins the citation already there.
   - The **References** list below the draft builds itself from what you cite, and flags keys that are not in the library. Drafts save as you type; **Download .md** gives the Markdown, which Pandoc can turn into Word or PDF.
   - **Import .docx** on **Write** turns a Word draft into a new document: headings, lists, quotes, bold and italics carry over. Mendeley Desktop, Mendeley Cite and Zotero citations, and typed ones such as `(Smith et al., 2020)`, become `[@Smith2020]` when every paper they cite is in the library (import the .bib first); the rest keep their text and are listed after the import. The reference list and any table of contents are left out, since Write builds its own reference list. Tables come in as plain paragraphs; footnotes and images are not imported.
   - **Images:** paste or drop a picture into a draft, or type `/` and pick **Image**. kenrei keeps it in the library file and writes `![name](/images/12)`; the picture shows in place, and the Markdown appears when the cursor is on that line. PNG, JPEG, GIF, WebP and BMP up to 25 MB. **Download .md** writes full `http://127.0.0.1:8406/images/…` addresses, so Pandoc can fetch the pictures while kenrei is running. Image links to the web work too.
   - Every heading shows how many words its section holds, counting the subsections under it. Citations, code and the heading itself are left out.
   - Type `/` at the start of a line or after a space for blocks: headings, lists, to-dos, quotes, code, a divider, a citation or an image.
   - **Argument checks** read every cited sentence against your claim library as you write, and underline what does not hold up. Hover an underline for the reason; the top bar counts them, and clicking the count (or **F8**) goes to the next one.
     - *Error:* you cite a paper that your library records as **contradicting** the claim the sentence makes.
     - *Warning:* the sentence uses strong wording (*demonstrates*, *proves*, *causes*, *clearly*…) but the paper cited only **partially supports** the claim, or the claim rests on one paper.
     - *Warning:* the claim is **contested**: a paper in your library contradicts it, and the sentence neither cites it nor says so (*however*, *although*, *conflicting*…).
     - *Note:* no claim in your library links the cited paper to what the sentence says.

     A sentence is matched to the claim it makes the same way suggestions are found: the best search result that shares at least two words with it and links one of the papers it cites. Hedged sentences (*suggests*, *may*, *is associated with*) are not warned about strong wording. Every check is a word list or a count, so each warning says why it is there (see `check/`).
4. **Search while writing.** Paste a draft sentence on **Search**. Results update as you type: ranked claims, the words that matched, and the papers behind each claim, grouped by label. Click a citekey to copy it.
5. **Getting around.** A sidebar lists your documents and the library.
   - **Ctrl/Cmd+K** opens the quick switcher: type to jump to any document, paper or claim, or to search claims, start a document or add a paper from a pasted DOI.
   - **Ctrl/Cmd+\\** hides the sidebar; **Suggestions** in the Write page's top bar hides the suggestions panel. Both are remembered.
   - The theme button at the bottom of the sidebar cycles system, light and dark.
6. **Views.**
   - A **paper** page shows every claim that paper bears on.
   - A **claim** page shows every paper behind the claim, grouped by link type, and flags claims that rest on a single source.
7. **Look for evidence against a claim.** On a claim's page, **Look for evidence against this claim** asks PubMed for papers that share the claim's words and contain negative wording (*no association*, *did not*, *failed to*, *contrary to*…). kenrei reads the abstracts of the first 30 and ranks them by the single sentence that most directly pushes back on the claim, which it shows with the claim's words and the negative wording marked. If every claim word together finds fewer than five papers, it searches for any of them instead. The query is shown and can be edited. **Add and link** adds the paper to your library (or uses the copy you already have) and links it to the claim, as *contradicts* unless you choose otherwise, with the sentence as the quote. From a terminal: `kenrei challenge <claim number>`.

### Labels: supports, partially supports, contradicts, neutral

Suggestions on **Write**, **Search** and **Decks** come in two steps. BM25 finds the claims closest to your sentence, as before. Then [tenbin](https://github.com/ShashankRaoCoding/tenbin), a small model that runs on your machine, reads what each of the top 20 papers says next to your sentence and labels it, with how sure it is.

- **What is compared:** the quote saved with the paper, or the claim itself if there is no quote. A quote gives a better label, since it is the paper's own words.
- **Supports or partially supports:** a paper *supports* your sentence only if it backs everything in it. If yours says what the paper does and adds something, the paper *partially supports* it, and a note reminds you that the extra detail needs a source. *Neutral* papers do neither.
- **What it can miss:** a sentence starting with "It" or "This" is judged without the one before, so name the subject. It can also accept "is caused by" from a paper that only says "is".
- **The percentage** is the model's confidence in its label, not the strength of the evidence. It learned from everyday English, so check labels that matter.
- **First start.** kenrei shows a set-up page that offers to install tenbin (about 150 MB with its model; needs Python 3.11 or later). It goes in a folder of its own beside kenrei's binary and leaves your Python packages alone. kenrei opens when the model has loaded; later starts wait a few seconds for it to load.
- **Without it.** Choose **Carry on without it** and suggestions have no labels. kenrei does not ask again; `/setup` installs it later. `--no-tenbin` skips it altogether, and `--tenbin CMD` or `$KENREI_TENBIN` uses a tenbin of your own.
- **Contradictions on record.** A paper linked to a claim as *contradicts* (from **Look for evidence against this claim**, or an older library) with no quote is still shown as *contradicts*, without a percentage.

### Count keywords in PubMed

**Count keywords** (under **Tools** in the sidebar, or `kenrei count`) measures what share of the papers for a PubMed query mention each keyword. It came from [kazu](https://github.com/ShashankRaoCoding/kazu) and keeps kazu's keyword rules, modes and output. Unlike kazu it keeps no cache: full text from PubMed Central is read in memory to be searched and never written to disk, so every run reads PubMed afresh.

On the page, a count runs in the background with its progress shown, and can be stopped. Finished counts are kept in the library (the ratios and each paper's PubMed details, not abstracts or full text). Click a keyword to list the papers that mention it, add any of them to the library with one click, or download the CSVs.

```sh
kenrei count -q '(Drosophila AND "muscular dystrophy") NOT review' -k RNAi -k 'screen*' -k 're:CRISPR|Cas9'
```

For each keyword it prints the papers that mention it out of the papers searched (e.g. `41/118`), a percentage and a bar. With several keywords it adds two rows: papers mentioning **any** of them and papers mentioning **all** of them. It writes `keyword_ratio_summary.csv` and `keyword_ratio_papers.csv` (one row per paper, a yes/no column per keyword); `--summary-out ""` or `--papers-out ""` skips one.

| Keyword | Matches |
| --- | --- |
| `RNAi` | RNAi, rnai, but not inside another word |
| `"loss of function"` | loss of function, loss-of-function |
| `'screen*'` | screen, screens, screening, screened |
| `'re:CRISPR\|Cas9'` | a Go regular expression (RE2: no lookarounds or backreferences) |

What is searched:

- **Abstracts** (default). These undercount methods that papers only name in their Methods sections.
- **Full text where available** (`--fulltext`): open-access full text from PubMed Central, abstracts for the rest. Mixed, so the share is diluted.
- **Full text only** (`--fulltext-only`): only papers with full text. A clean comparison, but it counts mentions anywhere, including introductions citing other work.
- **Methods sections only** (`--methods-only`): a hit means the paper used it.

`--include-title` adds titles. Papers with nothing to search are left out of the total, and the "Text searched" line says how many were searched each way. PubMed returns at most 10,000 papers per query (`--max` to read fewer).

### Flows: figures linked to your analysis

**Flows** (under **Tools**) are pipelines of your own Python functions, wired together as nodes on a canvas in kenryu, the node editor for Python functions, installed on the same machine. A figure from a flow goes into a document as a link, the way a symlink points at a file, so the figure in your draft stays tied to the analysis that made it.

- **Your functions are the nodes.** Every public function in a `.py` file in the nodes folder becomes a node, and its type hints decide its shape: `int`, `float`, `bool`, `str` and `Literal[…]` parameters are settings; anything else (`DataFrame`, `Figure`, `AnnData`…) is a socket that only joins matching types; the return type is the output. The folder is `--nodes DIR`, else `$KENREI_NODES`, else `kenrei-nodes` beside the library. kenrei makes it, empty, the first time it starts kenryu.
- **Add a figure.** In a document, type `/` and choose **Figure from a flow**. Pick a flow (or start one), select the node that draws the figure, and press **Insert figure**. The document gets `![Volcano plot](/fig/3/7.png)`: node 7 of flow 3.
- **Follow or pin.** A figure like that *follows the flow*: change a setting, a link or the code of a function it uses, and it is redrawn. Click the figure to open its flow beside the document, and **Pin** freezes the flow as it is: the link becomes `/fig/3@2/7.png`, version 2, and that figure is kept however the flow changes. Pinning is per figure. When a pinned figure's flow has changed since, its caption says so; **Update pin** moves it to the flow as it is now, and **Follow the flow** unpins it.
- **Caption.** Under each figure the editor shows the flow and node it comes from, whether it follows the flow or which version it is pinned to, and any warning: the flow changed, the node is gone, or the figure could not be redrawn (with kenryu's error).
- **kenryu.** Flow needs kenryu 0.3 or later installed where kenrei runs (`pip install kenryu`), with whatever packages your functions import. kenryu listens on `127.0.0.1:8650` (`--kenryu-port`). If a kenryu is already running there, kenrei uses it, with that kenryu's own nodes folder; otherwise kenrei starts one the first time a flow is opened or a figure has to be drawn, runs it as `kenryu` (else `python3 -m kenryu`; `--kenryu` or `$KENREI_KENRYU` to choose the command), and stops it with kenrei. Figures already drawn are kept in the library, so opening a document does not start kenryu unless a figure needs drawing.
- **Export.** **Download .md** writes full `http://127.0.0.1:8406/fig/…` addresses, like images, so Pandoc can fetch the figures while kenrei runs. **Export .py** on the canvas writes a flow as a plain Python script that runs without kenrei or kenryu.

### Decks: slides that cite and animate

**Decks** (in the sidebar) are presentations kept in the library beside your drafts. They cite papers with the same `[@Smith2020]` keys, and objects with the same id on consecutive slides morph into each other. The morph editor that used to be ryusei now lives here; **Import** on the Decks page reads an old ryusei `scene.json`.

- **Make a deck.** Start an empty one on **Decks**, or use **Make slides** on a draft: you get one slide per `##` heading, and the **Draft** panel lists the draft's cited sentences and figures. Drag one onto a slide and it keeps its citations, or its flow link and pin.
- **Objects.** Text boxes (Markdown emphasis, `-` bullets, `[@key]` citations), rectangles and circles (one shape, `round` 0 to 1), lines and arrows, pie and bar charts, pictures, figures from a flow, a lone citation, and a reference list.
- **Morph.** Duplicate a slide (Ctrl+Shift+D) and change things on the copy: same id = morph, an id on one side only = fade. Each object can have its own easing and delay; **Stagger** spreads delays across a selection.
- **Builds.** Give an object a build step and it appears on that click within the slide; an entrance (fade, draw, grow, rise, count up) says how. Each slide has its own camera, so a slide zoomed onto one panel of a figure flies into it.
- **Console.** The `>>>` prompt under the slide runs a small Python that draws. What it draws are ordinary objects; the code itself is never saved. See [Draw with code](#draw-with-code).
- **Citations.** The deck's reference style (APA, Harvard, Vancouver, NLM) applies to every citation in it. Numeric styles number papers by first appearance across the slides the audience sees; speaker notes are not counted. A reference list shows either its own slide's papers, as a footer, or the whole deck's. Keys not in the library show in the accent colour, and finished sentences get the same suggestions and argument checks as on **Write**.
- **Present.** **Present** (F5) opens the deck full screen from the current slide. Click, Space or → plays the next step or slide; ← steps back with no animation; the presenter view shows notes and the next slide.
- **Export.** A single `.html` file that presents offline, animations included; PDF, one page per slide as it ends; a PowerPoint file with the whole deck on **one slide**, where every object is a real shape and every morph, entrance and exit is a PowerPoint animation (what PowerPoint cannot morph, such as new wording or a rectangle turning into a circle, crossfades along the same path); MP4 or WebM recorded while it plays; GIF; or the scene as JSON.
- **In a draft.** `![Slide 3](/deck/4/s7.png)` puts a slide's final look into a document, and it follows the deck as it changes.

### Draw with code

The prompt at the bottom of a deck (Ctrl+`) takes Python and draws on the slide you are editing:

```python
for i in range(10):
    for x in range(10):
        box(200 + i * 40, 150 + x * 40, 32, fill=mix("accent", "muted", i / 10), id=f"b{i}_{x}")
```

- **Typing.** Enter runs a finished line; inside a block it starts a new one, and an empty line runs the block. Ctrl+Enter always runs. ↑ and ↓ go through what you ran. `help()` lists everything.
- **Drawing.** `box`, `circle`, `line`, `arrow`, `text`, `bar`, `pie` and `cite`, placed by their centre. (0, 0) is the bottom left of the slide and (`W`, `H`) = (1280, 720) the top right, as on a graph; the side panel's `y` counts the same way. All take `fill`, `rot`, `opacity`, `step`, `exit`, `enter`, `ease`, `delay` and `id`. Each returns its object, so `b = box(100, 100)` and then `b.x += 50` moves it.
- **Morphs.** Give objects an `id` made from the loop variables. `copy_slide()` then drawing the same ids elsewhere makes them glide there. An id already on the slide is replaced, so running a loop again changes what it drew.
- **Nothing is stored.** The code is not in the deck, its exports or the browser's storage. The ↑ history, variables and **Undo run** last until the page is closed.
- **All or nothing.** A program that fails draws nothing and stays in the prompt to be fixed. **Undo run** takes back a run and leaves later edits by hand alone. A run stops after 5 seconds or 20,000 objects.
- **The language.** Numbers, strings, f-strings, lists, tuples, dicts, comprehensions, `if`, `for`, `while`, `def`, `lambda`, the usual built-ins, `math` and `random`. It is read by kenrei itself (`dsl.js`), needs no Python installed, and has no classes, exceptions, files or packages such as numpy.

### Seed from a finished document

```sh
kenrei import dissertation.bib
kenrei seed dissertation.docx --key answer-key.tsv     # add --dry-run to preview, -v to list every sentence
```

Every sentence that carries a citation becomes a claim (the sentence with its citation removed), linked as *supports* to the cited papers. `seed` reads:

- Mendeley Desktop and Zotero citation fields (`ADDIN CSL_CITATION {…}`), matched by DOI, then title, then first author and year
- Mendeley Cite content controls (`MENDELEY_CITATION_v3_…`)
- plain typed author–year citations such as `(Smith et al., 2020; Doe, 2019a)` and `Smith et al. (2020)`, matched by first author and year

Typed numeric citations (`[12]`) carry no paper information, so they are reported as unmatched. If an author and year match more than one paper, the citation is reported as ambiguous and not linked. Running `seed` twice reuses existing claims.

### Evaluate search

The headline metric is the **top-3 hit rate**: how often the cited paper appears among the papers linked to the first three results.

1. `seed --key answer-key.tsv` writes one row per matched sentence: `claim_id, citekeys, original, rewrite`.
2. Fill the `rewrite` column for about 30 rows, phrasing each sentence the way a fresh draft would.
3. Run `kenrei eval answer-key.tsv` (add `-v` for every case). It prints the misses and `top-1 / top-3 / top-10 / MRR`.
4. Re-run after every search change to see which steps actually help.

`kenrei search "a draft sentence"` runs the same search from the terminal.

## How search works

Search is deterministic, so every result can be explained and reproduced.

- The draft sentence has its in-text citations and stopwords removed. The remaining words are OR-ed into an SQLite FTS5 query (`search/`, pure functions).
- FTS5 ranks claims by **BM25** over claim text, tags and notes, with weights 1 / 2 / 0.5. It uses Porter stemming, so `regulate` matches `regulates`.
- Each result shows the matched words highlighted, the query terms and the score.
- tenbin then labels the papers found. It does not change the order.

## Layout

A request goes through three layers, and each only calls the ones below it:

```
ui/      reads the request, calls one function, writes the answer
app/     the logic: plain arguments in, results and errors out, no HTTP
store/   every query        bib/ cite/ docx/ pdf/ …   the tools app/ uses
```

To add a feature, write its logic in `app/<feature>/`, then a handler in `ui/<feature>.go` that parses the request and calls it. Handlers return errors rather than writing them: `app/problem` says what is wrong, and `ui/handler.go` turns that into an HTTP status. A test fails if anything in `app/` imports `net/http`.

| Feature | Handlers | Logic |
| --- | --- | --- |
| Set-up page | `ui/setup.go` | `stance/` |
| Search, labels, quick switcher | `ui/search.go` | `app/claims/`, `app/switcher/` |
| Claims | `ui/claims.go` | `app/claims/` |
| Evidence against | `ui/evidence.go` | `app/evidence/` |
| Papers, import | `ui/papers.go` | `app/papers/` |
| Write | `ui/drafts.go`, `ui/images.go` | `app/drafts/`, `app/images/` |
| Decks | `ui/decks.go` | `app/decks/` |
| Count | `ui/counts.go` | `app/counts/` |
| Flows and figures | `ui/flows.go` | `app/figures/` |

| Directory | Contents |
| --- | --- |
| `cli/` | Starting kenrei from a terminal: flags, environment, `Serve`. The other commands are there but not connected (see `cli/doc.go`) |
| `store/` | Schema (`schema.sql`) and every query, one file per table |
| `search/` | Pure query building (sentence → terms → FTS5 MATCH) |
| `app/` | The logic behind each page, one package per feature |
| `ui/` | Handlers, templates, static assets (htmx, Pico classless). `view.go` renders pages, `request.go` and `response.go` hold what handlers share |
| `ui/editor/` | Source of the Write page editor (CodeMirror 6); `npm install && npm run build` writes `ui/static/editor.js`, which is committed so building kenrei needs only Go |
| `server/` | Thin layer over [kumo](https://github.com/ShashankRaoCoding/kumo)'s HTTP server (`kumo.New`, `kumo.Guard`); the library file is opened by `store/` |
| `bib/` | BibTeX parser and importer |
| `lookup/` | Link → DOI/PMID/arXiv (pure), metadata from doi.org, NCBI or page meta tags |
| `docx/` | Cited-sentence extraction from .docx |
| `seed/` | .docx to claims and links, answer-key export |
| `eval/` | Top-k hit rate and MRR |
| `check/` | Argument checks for a cited sentence (Write page warnings) |
| `challenge/` | Evidence against a claim: PubMed query, abstract reading and ranking |
| `pubmed/` | The one NCBI E-utilities client: shared rate limit, retries, search, PubMed records and PMC full text (in memory) |
| `count/` | Keyword shares in PubMed abstracts or PMC full text (from kazu) |
| `internal/xmltree/` | Lenient XML tree for PMC full text (from kazu) |
| `stance/` | The link to tenbin behind the labels: installs it, starts and stops it, and asks it to judge sentences |
| `internal/child/` | Starting and stopping the helper programs, kenryu and tenbin |
| `flow/` | The link to the installed kenryu behind Flows: finds or starts it on port 8650, serves its canvas at `/kenryu/` and asks it to draw figures |
| `cite/` | Reference styles (APA, Harvard, Vancouver, NLM): in-text citations and reference lists for Write, Word and PDF export, and decks |
| `ui/static/deck/` | Decks in the browser: `engine.js` (scene, morph, builds, drawing), `editor.js`, `player.js` (presenting), `export.js` (offline .html), `pptx.js` (PowerPoint slide), `gif.js`, `console.js` (the prompt and what it can draw), `dsl.js` (the small Python it runs) |

`store`, `search`, `app` and `ui` are kept apart so that a CLI, or a different search, can replace one layer later. The SQLite driver sits alone in `store/driver.go`.

## Roadmap

1. **v0.2:** TF-IDF cosine similarity search; single-source claim report.
2. **v0.3:** field synonym list (for example GRN = gene regulatory network), applied before ranking; tag browser.
3. **v0.4:** draft checker: paste a whole section and flag sentences with no matching claim.
4. **Later:** export claims as Markdown notes.

Open questions: nestable claims; keeping citekeys in sync when the Mendeley library changes; inserting citations into Word directly.
