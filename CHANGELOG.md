# Changelog

## Unreleased

- Adds a step-by-step guide with real screenshots: docs/data-sample-report-guide.pdf.
- Corrects the macOS start steps in the README. The downloaded file can't be opened by double-clicking or with right-click, Open; it has to be started from Terminal.
- Adds a README section on sending the zip with the CODERCOPS upload form, and links the form from the top of the README.

## v0.1.0 (16 October 2026)

First version.

- Describes every file in a folder and picks a 10% sample of each kind of data: code, text and documents by o200k_base tokens, tables by rows, audio and video by seconds, images, CAD and other files by count.
- Reads type-specific facts for code, text, PDF and Office documents, CSV, JSON, Excel, Parquet, SQLite and SQL dumps, common image, audio and video formats, and DWG, DXF, IFC, STEP, STL, OBJ, glTF, Revit, SketchUp and Rhino files.
- Keeps vendored dependencies, build output, generated and minified files, lockfiles, duplicate copies and files with secrets out of the sample, and counts them in the metadata.
- Lists personal data found in the sample without changing it, and can hide folder and file names.
- Writes metadata.json, inventory.csv, sample-index.csv, report.html, report.pdf and report.xlsx into one zip.
- The page's upload button opens the CODERCOPS upload form (https://forms.gle/NDiJ8coDwcdkAvG9A); builds can point it at another form.
- A zip over 9 GB is split into parts (`.zip.001`, `.002` ...) that each fit a 10 GB upload; the page offers one download per part.
- Local browser page and command line. Optional GitHub pull request and issue counts and an optional AI description with the owner's own key.
