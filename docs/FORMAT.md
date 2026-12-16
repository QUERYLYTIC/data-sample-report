# Output format

This page describes the files in a data-sample-report zip, for anyone who reads them with scripts. Field names are stable within a major version.

## Split zips

A zip over 9 GiB is cut into `name.zip.001`, `name.zip.002` and so on, each at most 9 GiB, so every part fits a 10 GB upload. The parts are plain byte slices of one zip: joined in order (`cat name.zip.0* > name.zip`) they are the original zip byte for byte.

## Units

| Type | Unit | Notes |
|---|---|---|
| `code`, `text`, `document` | `tokens` | o200k_base tokens. Notebooks count cell sources only. |
| `table` | `rows` | Data rows, not counting the header row. |
| `audio`, `video` | `seconds` | |
| `image`, `cad`, `other` | `files` | |

A file that the tool could not measure in its type's unit (a scanned PDF, a legacy `.doc`, audio in a format it can't read without ffprobe) falls back to `files`. That is why a type can show up in more than one group.

## metadata.json

| Field | Meaning |
|---|---|
| `tool` | `name`, `version`, `generated_at` (UTC, RFC 3339), `brand` |
| `dataset` | `name` (masked when `names_masked` is true), `names_masked`, `ffmpeg_available` |
| `sample_rate` | Always `0.1` |
| `seed` | The seed of the sample. The same data gives the same seed. |
| `totals` | `files`, `bytes`, `eligible_files`, `eligible_bytes`, `sampled_files`, `sampled_source_bytes` |
| `groups[]` | One entry per type and unit: `type`, `unit`, `files`, `bytes`, `units`, `eligible_files`, `eligible_units`, `target_units`, `sampled_files`, `sampled_units`, `sampled_percent_of_eligible`, and `subtypes[]` (`name`, `files`, `bytes`, `units`, `eligible_units`, `sampled_units`) |
| `excluded[]` | Files kept out of the sample, by reason: `name`, `files`, `bytes` |
| `duplicates` | `groups`, `extra_copies`, `extra_bytes` |
| `extensions[]` | The 60 largest extensions by bytes: `name`, `files`, `bytes` |
| `top_level_folders[]` | The 60 largest top-level folders: `name`, `files`, `bytes` |
| `size_bands[]` | Files and bytes in six size bands |
| `modified` | `oldest` and `newest` file modification times |
| `largest_files[]` | The 20 largest files: `path`, `type`, `size` |
| `code` | `test_files`, `test_tokens`, `dependency_manifests[]` (`path`, `kind`, `dependencies`), `license_files[]` (`path`, `license`) |
| `git` | `commits`, `commits_on_head`, `merges`, `first_commit`, `last_commit`, `active_months`, `contributors`, `local_branches`, `remote_branches`, `tags`, `git_dir_bytes`, `commit_messages[]` (only with `--commit-messages`), `note` |
| `github` | `pull_requests_open`, `pull_requests_merged`, `pull_requests_closed`, `issues_open`, `issues_closed`, or a `note` saying why it was skipped |
| `ai_description` | `text`, or a `note` saying why it was skipped |
| `privacy` | `secret_files[]` (`path`, `rules`), `personal_data_in_sample[]` (`path`, `counts`), `personal_data_totals` |
| `sample` | `items`, `cut_files`, `notes[]` (for example when a type could not reach 10%) |
| `notes[]`, `errors[]` | Anything the owner should know, and files that could not be read |
| `files[]` | Every file of the complete data; see below |

### files[]

| Field | Meaning |
|---|---|
| `path` | Path inside the dataset, with `/` separators |
| `size`, `modified`, `sha256` | Size in bytes, modification time, content hash (not computed for vendored and build folders) |
| `type`, `subtype` | For example `code` / `Python`, `table` / `CSV`, `cad` / `IFC` |
| `unit`, `units` | How the file is measured and how much it holds |
| `excluded` | Why it stayed out of the sample: `vendored dependency`, `build output`, `generated`, `minified`, `lockfile`, `duplicate`, `secret`, `empty`, `unreadable`, `symlink`, `system file`, or empty |
| `duplicate_of` | For duplicates, the copy that stays eligible |
| `secret_rules` | Names of the secret rules that matched. Values are never stored. |
| `details` | Type-specific facts. Examples: `lines`, `code_lines`, `comment_lines`, `tokens`, `test`, `manifest`, `dependencies`, `license` (code); `words`, `script`, `language`, `encoding` (text); `pages`, `slides`, `scanned` (documents); `rows`, `columns`, `column_details`, `sheets`, `tables`, `delimiter` (tables); `width`, `height`, `camera_make`, `gps` (images); `duration_seconds`, `audio_codec`, `video_codec`, `sample_rate`, `frame_rate` (media); `autocad_version`, `schema`, `layers`, `entities`, `entity_types`, `triangles`, `revit_version` (CAD); `analysis_error` when a file could not be read |
| `sampled`, `sample_units`, `slice`, `sample_path` | Whether it is in the sample, how much of it, which part (for cuts), and where it sits in the zip |

## inventory.csv

One row per file, with the columns `path`, `type`, `subtype`, `size_bytes`, `modified`, `sha256`, `unit`, `units`, `excluded`, `duplicate_of`, `sampled`, `sample_units`, `slice`, `details`. `details` holds the same facts as `files[].details`, written as `key=value; key=value`.

## sample-index.csv

One row per sampled item, with the columns `path`, `sample_path`, `type`, `subtype`, `unit`, `units_in_file`, `units_taken`, `whole_or_cut`, `range`.

`range` reads like `lines 120-480 of 2000`, `pages 5-9 of 40`, `00:01:20.0 to 00:01:50.0 of 00:05:00.0` or `100 of 1000 rows, evenly spread`.

SQLite databases are sampled as one CSV per table, in a folder named after the database file with `.tables` added.

## summary.csv (several datasets)

One row per dataset: `dataset`, `folder`, `files`, `bytes`, `eligible_files`, `sampled_items`, then for each type `<type>_eligible`, `<type>_sampled` and `<type>_unit`.
