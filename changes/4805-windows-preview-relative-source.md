### General

- On Windows, `import --dry-run` opened through a folder link now copies and compares the same relative source folder outside the project, such as `../shared/rules`, that `import` writes. It took `..` from the folder the link leads to, so it could plan another folder and end differently from the real run (#4805).
