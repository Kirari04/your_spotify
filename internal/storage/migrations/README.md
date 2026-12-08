# SQLite migrations

Goose applies each SQL migration in a transaction with foreign keys enabled.
The schema change and its Goose version commit together. Stop application
instances using the database before upgrading. An empty `.startup` file next to
the database coordinates concurrent opens during WAL setup and migrations.
Leave that file in place while instances can open the database.

Prefer SQLite's direct `ALTER TABLE` forms when they can express the change.
For a table rebuild, inventory incoming foreign keys, including transitive
cascades, as well as indexes, triggers, and views. Dropping `listens` cascades
to `listen_artists`. In a normal Goose transaction, setting
`PRAGMA foreign_keys=OFF` has no effect, and deferring constraints still allows
cascades. `PRAGMA foreign_key_check` alone cannot detect missing child rows.

For a `listens` rebuild with the current schema, use this order within a single
Goose transaction.

1. Copy the full `listen_artists` rows into a temporary staging table.
2. Create the replacement `listens` table and copy the rows with their IDs.
   Drop the triggers on `listen_artists` that reference `listens` before
   renaming the replacement table.
3. Drop the old table and rename the replacement to `listens`.
4. Restore the staged credits with a plain `INSERT ... SELECT` so any invalid
   row fails the migration and rolls back the rebuild. Recreate affected
   indexes, triggers, and views, and drop the staging table.
5. Test an upgrade from the previous schema with populated parent and child
   tables. Compare the full credit rows and run `PRAGMA foreign_key_check`.

Adapt the staging and restore order to cover all affected dependent tables if
the schema changes. See `TestGooseRebuildPreservesListenCredits` for the
transactional pattern with real listens and credits.
