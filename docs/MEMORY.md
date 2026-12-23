# Project memories

The memory store is shared by directories under the same Git worktree. A linked
worktree or nested repository gets its own store. Outside Git, Celeste uses the
resolved working directory. The model sees the index. `recall_memory` searches
names, descriptions and bodies for a literal, case-insensitive substring. It
returns up to five matching notes with their names, dates and ages. Verify
historical observations against current code before acting on them.

The recall scan checks the first 512 parseable notes in filename order. The
query is limited to 256 bytes. It skips files over 256 KiB and symbolic links,
and returns at most 2 KiB of body text per match.

## Importing old notes

On first setup or use of a memory command, Celeste checks legacy stores in
`~/.celeste/projects/<hash>/memories/`. A legacy note must identify a directory
whose hash matches its store and whose current worktree matches this one.
For older notes without a recorded directory, run `celeste memories` in their
original directory. Invalid, oversized and ambiguous entries stay in place.
A name collision keeps both versions. The imported copy gets the old directory
hash and an ordinal in its name.

The original files are retained. Before rolling back, stop all clients, back up
the destination and consult its `.cwd-migration.json`. Each import maps a
source hash and filename to its destination and digest. Remove only unchanged
imported copies with `celeste forget <name>` and keep any subsequent edits
separately. Leave the manifest in place to avoid re-importing forgotten notes.
