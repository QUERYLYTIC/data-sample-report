# data-sample-report

A tool from CODERCOPS for data owners. Point it at a folder and it writes one zip with two things in it:

- a description of all the data in the folder (every file, its type, its size and the facts that matter for its type), and
- a 10% sample of that data, picked so it represents the whole.

It works on code repositories, documents and text, tables and databases, images, audio, video, CAD and BIM files, and anything else in the folder. It runs on your computer, and it never uploads anything by itself. You look the zip over and decide whether to send it. If you do, you upload it in the [CODERCOPS upload form](https://forms.gle/NDiJ8coDwcdkAvG9A).

## Run it

The [step-by-step guide (PDF)](docs/data-sample-report-guide.pdf) walks through every step below with real screenshots, from the download to the upload.

1. Download the program for your computer from the [releases page](https://github.com/QUERYLYTIC/data-sample-report/releases): `windows-amd64.exe` for most Windows PCs, `darwin-arm64` for Apple silicon Macs, `darwin-amd64` for older Intel Macs, `linux-amd64` for most Linux PCs.
2. Start it. On Windows, double-click the `.exe`. On a Mac or Linux, start it from Terminal (see below). A page opens in your browser.
3. Pick the folder, choose the options you want, and press **Create my report**.
4. When it is done, download the zip, open `report.html` inside it, and look through the `sample` folder.
5. Upload the zip in the [CODERCOPS upload form](https://forms.gle/NDiJ8coDwcdkAvG9A). The page's **Open the upload form** button opens the same form. [Send it to CODERCOPS](#send-it-to-codercops) below says what the form asks for.

The page only runs on your own computer (it listens on `127.0.0.1`) and needs a private link the program prints, so no website can use it. Keep the small program window open while you use the page, and close it when you are done.

The program is not signed with an Apple or Microsoft certificate yet, so the first start needs an extra step:

- **macOS:** double-clicking the download does not work, because Finder treats it as a document. Open Terminal and run these four lines (use `darwin-amd64` on an Intel Mac):

  ```sh
  cd ~/Downloads
  chmod +x data-sample-report-v0.1.0-darwin-arm64
  xattr -d com.apple.quarantine data-sample-report-v0.1.0-darwin-arm64
  ./data-sample-report-v0.1.0-darwin-arm64
  ```

  If macOS says the program was "Not Opened", click **Done** (not Move to Bin, which deletes it) and run the `xattr` line and the last line again. macOS 26 offers no Open Anyway button for it.
- **Linux:** run `chmod +x` on the file, then start it with `./` and its name.
- **Windows:** if SmartScreen says it protected your PC, click **More info**, then **Run anyway**.

You can check the download against `SHA256SUMS.txt` on the releases page.

## Send it to CODERCOPS

Upload the zip in the CODERCOPS data form: [forms.gle/NDiJ8coDwcdkAvG9A](https://forms.gle/NDiJ8coDwcdkAvG9A). The **Open the upload form** button on the program's page opens the same form.

- Sign in to Google when the form asks. Google needs an account for file uploads. We reply to the email address the form records.
- The form asks for your name, your company type, industry and region, and why you have the right to license the data. Then you tick the kinds of data in your folder, say how much of it was made with AI tools, and tick the three confirmations.
- Add the zip under the upload question. It takes up to 5 files of 10 GB each. A zip over 9 GB comes in parts (see [What is in the zip](#what-is-in-the-zip)), so add every part. If your data needs more room than that, say so in the last question and we will send another way to share it.
- Check the zip before you press **Submit**. Files can't be changed or removed after that.

The [step-by-step guide (PDF)](docs/data-sample-report-guide.pdf) shows each question of the form with screenshots.

## What is in the zip

| File | What it holds |
|---|---|
| `report.html` | A readable summary. Opens in any browser, works offline. |
| `report.pdf` | The same summary, for printing. |
| `report.xlsx` | Summary, inventory, sample and privacy sheets for Excel. |
| `metadata.json` | Everything about the complete data, for scripts. The fields are in [docs/FORMAT.md](docs/FORMAT.md). |
| `inventory.csv` | One row per file of the complete data: path, type, size, units, why it stayed out of the sample (if it did), and whether it was sampled. |
| `sample-index.csv` | One row per sampled item: taken whole or cut, and which part. |
| `sample/` | The 10% sample, in the original folder layout. |

If the folder holds several repositories, each one gets its own folder with these files, and the zip also has `summary.html` and `summary.csv` covering all of them.

A zip over 9 GB is split into parts named like `myfolder-data-sample-report.zip.001`, `.002` and so on, each under the form's 10 GB limit, and the page shows one download button per part. Upload every part. To join them again: `cat myfolder-data-sample-report.zip.0* > myfolder-data-sample-report.zip` on macOS or Linux, `copy /b myfolder-data-sample-report.zip.001+myfolder-data-sample-report.zip.002 myfolder-data-sample-report.zip` on Windows (list every part), or open the `.001` file with 7-Zip.

## How the 10% is measured

Each kind of data is measured in the unit that fits it, and each kind gets its own 10%:

| Kind | Unit | What else is recorded |
|---|---|---|
| Code | tokens (o200k_base) | language, code, comment and blank lines, dependency files and dependency counts, test files, licenses |
| Text | tokens | lines, words, encoding, script and likely language |
| Documents (PDF, DOCX, PPTX, ODT, RTF, EPUB) | tokens | pages or slides, words, language; scanned PDFs are counted as files |
| Tables (CSV, TSV, JSON lines, JSON arrays, Excel, Parquet, SQLite, SQL dumps) | rows | columns, likely column types, share of empty cells, sheets and tables |
| Images | files | format, width and height, colour model, camera make and model, whether GPS data is present |
| Audio and video | seconds | container, codecs, duration, sample rate, channels, resolution, frame rate |
| CAD and BIM (DWG, DXF, IFC, STEP, STL, OBJ, Revit, SketchUp and more) | files | file version or schema, layers, entity counts, triangle and vertex counts |
| Everything else | files | size and the first bytes |

Files are taken whole, in a random order that is spread across the folders, until the next file would go past 10%. That file is then cut to fill the gap: a run of lines for code and text, a page range for PDFs, a clip for audio and video. Tables are the exception: every table keeps its header and 10% of its rows, spread evenly through it. Images, CAD files and other files are never cut, so for those the sample is 10% rounded to whole files (at least one). A PDF can only be cut at page boundaries, so a document sample built from a few long PDFs can land a little above or below 10%; the report shows the real share for every type.

Cutting audio and video other than WAV needs [ffmpeg](https://ffmpeg.org/download.html). Without it the tool still reads durations for common formats, takes whole files, and the report says how far from 10% it landed.

The random order comes from a seed that is printed in the report. The same data gives the same seed, so running the tool again gives the same sample.

## What is left out of the sample

These files are counted in the metadata but never sampled:

- vendored dependencies (`node_modules`, `vendor`, `Pods`, virtual environments and similar),
- build output (`dist`, `build`, `target`, compiled binaries and similar),
- generated and minified files, and lockfiles,
- extra copies of the same file (one copy can still be sampled),
- files with passwords, keys or tokens in them, and secret files such as `.env` or private keys.

## Privacy

- Nothing leaves your computer unless you turn on one of the two options below.
- **GitHub counts** (off by default): adds the number of pull requests and issues. It uses your `gh` login or `GITHUB_TOKEN`, sends only the repository name, and reads back only counts.
- **AI description** (off by default): adds a few sentences describing the data, written by Anthropic, OpenAI or Gemini with your own key. Only names and counts from the metadata are sent, never file contents. Put the key in a file named `.env` next to the program (`ANTHROPIC_API_KEY=...`, `OPENAI_API_KEY=...` or `GEMINI_API_KEY=...`), or for Anthropic run `ant auth login`. The program reads only that `.env`, never one inside the folder being scanned. Each provider has a default model; `--model` picks another.
- Git history is read from the local `.git` folder as counts only: commits, merges, contributors, dates, branches and tags. No names, emails, branch names or messages are written unless you ask for commit messages, and then emails, links and branch names are removed.
- Personal data in the sample (emails, phone numbers, card numbers, public IP addresses, US social security numbers, GPS in photos) is counted and listed in the report for you to check. It is not changed.
- **Hide folder and file names** (`--mask-names`) replaces folder, file, sheet and table names with short codes everywhere in the zip. File contents are not changed, so look through the sample for names you don't want to share.

## Command line

```
data-sample-report scan FOLDER [options]

  --out DIR            where to write the report and zip (default ./data-sample-reports)
  --single | --multi   one report for the folder, or one per subfolder (default: one per repository when the folder holds two or more)
  --mask-names         replace folder and file names with short codes
  --github             add pull request and issue counts from GitHub
  --ai --llm anthropic|openai|gemini [--model NAME]
                       add a short AI description (names and counts only)
  --commit-messages    add commit subjects, with emails, links and branch names removed
  --seed N             use this seed instead of the one derived from the data
  --no-ffmpeg          don't use ffmpeg even if it is installed
  --quiet              print only the result

data-sample-report ui [--out DIR] [--no-browser]
data-sample-report version
```

Each run writes into a new folder under `--out`, so results from earlier runs never end up in a new zip.

## Build from source

You need Go 1.26 or newer.

```
go test ./...
go build -o data-sample-report .
```

`sh build.sh` builds all six release files into `dist/` with checksums. The page's upload button opens the CODERCOPS form; set `UPLOAD_URL=https://...` to point it at another form, and `VERSION=v0.1.0` to set the version.

## License

MIT. See [LICENSE](LICENSE). The bundled tokenizer vocabulary keeps its own MIT notice in `internal/tokens/o200k_base.LICENSE`.
