### General

- `lint` and `validate` report a rule whose `scope` is not one folder inside the project, such as a list or `../up`, as LINT013 on that rule. `validate` passed it, and `lint` showed only a budget warning on another file, while `sync` stopped.
