# Shipping a game version's patch

PMT ships what each version of a game changed, so that a user has the history from before they
installed it. This is how a version is added to that history before a release of PMT. A release
without it is still right: the app makes the same patch on each user's computer when it first reads
the new version.

## Steps to add a version

1.  Start the game once with its debug flag, as PMT's Launch does. Europa Universalis V says its
    version only in the log it writes then, and until it has, its version is left out.

2.  In the game's console, run the two commands that write the dumps. Neither prints anything:

    ```text
    script_docs
    dump_data_types
    ```

    Where this is skipped, the patch tells the files and their definitions, and no effect, trigger
    or modifier. Run the commands and the next step at any later time, and those are added to it.

3.  Run the generator from the repository's root:

    ```sh
    go generate ./internal/patch
    ```

    It reads every install of the three games that Steam or another store lists, and prints a line
    for each: the patch it wrote, or that there is nothing to add. Above that line it prints each
    of PMT's facts that the new version no longer bears out. `internal/facts/README.md` says what to
    do with those.

4.  Read the counts in the line. A patch that changes most of a game's definitions where the game
    changed little says that PMT reads them in a new way, and not that the game changed.

5.  Run the tests, which fail where the last patch and the snapshot are not of one version:

    ```sh
    go test ./internal/patch
    ```
