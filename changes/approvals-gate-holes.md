### General

- The approvals gate asks about a `sed -n` script whose bracket expression holds the delimiter, such as `s/[/]/g;/w out/x`. It read the script differently from sed and approved one that writes a file.
- The approvals gate follows a dangling relative link from where the link really is. Behind a linked folder it resolved the target inside the project and approved a write that landed outside it.
- A file rule ending in a slash, such as `Edit(secrets/)`, matches the files under that folder. It matched none, so an ask rule or a hook `if` written that way was skipped.
