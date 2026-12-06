### General

- Error and report output no longer prints a raw carriage return that a file name puts before a line break: the line is quoted. A carriage return stays raw only in text that ends with a Windows line break, as text read from a file does, and holds no other control (#4735).
