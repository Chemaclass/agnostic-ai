### General

- `sync` and every other spec load stop on a review `@path` line naming a file Git ignores, such as `.env`, and name the review and the file, so no generated file receives the ignored text. A cloned repository could commit such a review before the user creates the file. The rule holds for a review in any folder, personal ones included, and for a name in another letter case that the disk opens as the ignored file. A tracked file still inlines. Without Git, nothing changes, and Git is asked only for the files `@path` lines name (#4565).
