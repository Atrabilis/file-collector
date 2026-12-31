# Reading modes

`mode` decides which of the files that match `include` are read in each run.

| Mode | Takes | Use it for |
|---|---|---|
| `growing_file` | The newest file, from where the last run left it | A logger that appends lines to one file |
| `new_files` | The files not read yet, oldest first | A directory that receives a new file per measurement or per day |
| `last_n_files` | The `last_n_files` newest, whole | Daily files, when the previous ones may still change |
| `latest` | The newest, whole | One small file that is replaced |
| `all` (default) | All of them, whole | Loading history once |

"Newest" goes by the modification time of the file, not by its name. Subdirectories are not read.

- [`growing_file`](#growing_file)
- [`new_files`](#new_files)
- [The state](#the-state)
- [Incomplete last line](#incomplete-last-line)

## `growing_file`

- The position is saved only after the rows are committed.
- The last `replay_lines` lines (5 by default) are read again in each run, in case one of them was corrected.
- An unchanged file is not opened.
- A file that got smaller, or another file that became the newest, is read from the start.

Only the newest file is read. When a logger starts a new file, lines added to the old one after the last run are not
collected. If that can happen, use `new_files` or `last_n_files`.

## `new_files`

- A file is read when it is new, or when its size or modification time changed since it was read. A changed file is read
  whole.
- Empty files are noted without reading them, and read once they have content.
- A file that failed is not noted, so the next run tries it again.
- `modified_since` leaves out older files, for example when the history of a directory is already loaded.
- With nothing new, the run does not connect to the database.

As a reference, a run without new files over a directory with 117 000 files takes about 0.6 s, and its state takes about
8.5 MB.

## The state

`growing_file` and `new_files` remember what they read in `state_directory`, in one file per input and output, so an
output that fails does not hold back the others. The name of that file depends on the `name` and `directory` of the input
and on the schema and table of the output: **changing any of them starts again from the beginning.**

Losing the state loses no data. The next run reads everything again, and the output decides what to do with the repeated
rows; see [Storage](storage.md).

`new_files` saves its state every 30 seconds and at the end, replacing the file in one step. An interrupted run reads
again only what came after the last save.

## Incomplete last line

The newest file of a run may still be receiving data. If its last line has no line ending, it is left for a later run and
reported as `skipped_row ... unterminated last line held`: a number cut in half looks like a valid one. The last line of
the other files is always read.

This applies to delimited files, not to `webdynsun` or `xml`.
