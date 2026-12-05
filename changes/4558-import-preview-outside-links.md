### General

- `import --dry-run` stops where the import stops on a file that is a link leading outside the project, one it reads or one it would write through, with the import's message and exit code, and names the file as the import does. The preview copy used to hold such a link as a plain file with the outside text, so `--diff` printed that text. Files the import neither reads nor writes, and links inside the project, still preview (#4558, #4606, #4628).
