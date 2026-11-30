# Backups and the restore drill

Decision: ADR 0034, "Backups". Build step: 8.21. Files: `deploy/postgres/` (the image, `backup-loop.sh`, `backup-status.sh`), `deploy/docker-compose.prod.yml` (the `postgres` and `backup` services), `scripts/backup-drill.sh`, `scripts/backup-status.sh`.

## What is backed up, and what is not

| What | Backed up | How it comes back |
| --- | --- | --- |
| The Postgres database (every store, user, order, the audit) | Yes, WAL-G: a base backup each night and every WAL segment as it closes | Restore to any minute of the last 14 days (below) |
| Photos in the R2 bucket `encomendo-photos` | **No** (v1). They rely on R2's durability, so a photo deleted by mistake is gone | Nothing. Recorded as a risk in ADR 0034 |
| Redis (denylisted tokens, rate-limit counters) | No | Starts empty. Access tokens last 15 minutes, so a lost denylist is a short window |
| Caddy's certificates | No | Issued again by Let's Encrypt on start |
| `deploy/.env.prod` and the WAL-G key file | **No, and they are not in any backup** | Keep your own copies (see "The key") |

## How it works

- **WAL archiving.** `postgres` runs from `deploy/postgres/Dockerfile` with `archive_mode = on`, `archive_command = 'wal-g wal-push %p'` and `archive_timeout = 300`. Every closed 16 MB segment goes to the bucket, and while there are writes a segment is closed at least every 5 minutes.
- **Base backups.** The `backup` sidecar (same image) runs `wal-g backup-push` every night at 03:30 in America/Sao_Paulo, and once at once when no backup has ever succeeded, so a new host is covered within minutes. It connects over the network as `encomendo_backup`, reads the data volume mounted read only, and writes the time of its last success to its own volume. `backup-loop.sh` refuses to run as any other user.
- **The role.** `encomendo_backup` is `LOGIN`, `NOSUPERUSER`, `NOREPLICATION`, `NOBYPASSRLS`. It has `EXECUTE` on `pg_backup_start` and `pg_backup_stop`, the predefined role `pg_read_all_settings` (WAL-G reads `data_directory`), and `CONNECT` on `encomendo` (WAL-G lists the database's objects after a backup). It reads no table: the public schema is closed to it and RLS is forced. The drill checks that it is not a superuser and that the base backup connected as it.
- **Encryption.** WAL-G encrypts with libsodium before upload. The key is the file `/run/secrets/walg_key` (a Docker secret), 64 hex characters. It is not an environment variable, so it does not show in `docker inspect` or `env`; the drill greps both and every log for it, and checks that a different key cannot read a backup.
- **Retention is the bucket's, not WAL-G's.** A bucket lock keeps every object for 14 days and a lifecycle rule deletes objects after 15. No script here runs `wal-g delete` (the drill fails if one appears), so the backup token, which can write, cannot erase a recent backup, and neither can an attacker who steals it. The cost is that the bucket holds 15 days of base backups and WAL (about 15 times a day's WAL plus 15 base backups); at a small shop's size that is small.

## RPO and RTO

- **RPO: 5 minutes** of writes at most, when the host's disk is lost. Closed segments leave at once; `archive_timeout = 300` closes a segment every 5 minutes while there are writes. Writes in the open segment (the last 5 minutes) die with the disk. A host restart loses nothing: Postgres has its own WAL on the volume.
- **RTO: measured, on a small database, 13 to 22 seconds** over several runs (table below). In production it is the time to download the latest base backup plus the time to replay the WAL since it, up to 24 hours of it. Expect it to scale with the database size and your host's bandwidth to R2: a base backup of 1 GB downloads in roughly the time `1 GB / your bandwidth` plus decompression, and WAL replays at tens of MB per second. **Measure it on the production host with a real backup (below) and write the number here.**

## The measured drill

`scripts/backup-drill.sh` refuses to run unless its compose project is named `enc-drill-*`, is new, and Docker is the local `default` context with no `DOCKER_HOST` (its cleanup removes volumes). It runs on a throwaway stack of its own: Silo as the bucket, a throwaway key, nothing published on the host, torn down at the end with its volumes. It:

1. checks that nothing in `deploy/` or `scripts/backup-status.sh` runs `wal-g delete`;
2. builds the image, starts Silo and Postgres with archiving, applies every migration, seeds 1000 orders (as the superuser, in this stack only);
3. lets the sidecar take the first base backup, and checks it ran as `encomendo_backup`, that the role has no privilege beyond its job, that `backup-loop.sh` refuses `PGUSER=postgres`, and that nothing connected as `postgres` over the network;
4. writes 500 orders, notes the time **T**, writes 300 more, and waits for the WAL segment to be archived (with no failed archive attempt);
5. runs `scripts/backup-status.sh` (fine) and with a zero limit (alert);
6. checks that a different key cannot read the backup, and that the key is in no container config, environment or log;
7. restores into an empty scratch volume (`wal-g backup-fetch LATEST`, `restore_command = 'wal-g wal-fetch %f %p'`, `recovery_target_time = T`, promote), with `archive_mode` off so it cannot write into the backups' own prefix;
8. checks the restored database: the default locale is the builtin `C.UTF-8` (the drill overlay uses production's `POSTGRES_INITDB_ARGS`), the goose version equals the number of the latest migration file, the order count equals the count at T (1500, not the 1800 written), RLS is enabled and forced on every tenant table (the rule of `backend/test/integration/rls`), and the five roles exist.

Silo has no bucket lock, so the lock and the lifecycle rule are not drilled here; they are checked by hand on R2 (step 6 below).

Last run, on a 16-core, 19 GB Linux (WSL2) machine with Docker 29.4, 2026-11-30, database 13 MB, WAL-G v3.0.10, Postgres 17.12:

| Step | Time |
| --- | --- |
| Build the backup image (4.6 s with `--no-cache`, mostly the download) | 4.1 s |
| Silo, bucket and Postgres up | 8.7 s |
| Migrate and seed 1000 orders | 1.5 s |
| Base backup (sidecar, 13 MB) | 3.9 s |
| Archive the WAL segment | 1.0 s |
| Restore: fetch the base backup into the scratch volume | 17.8 s |
| Restore: replay the WAL up to T and promote | 3.8 s |
| **Measured RTO (fetch + replay)** | **21.6 s** |
| The whole drill | 64.3 s |

The fetch step varied between 9.8 and 17.8 s across runs on the same data (container start and Silo's disk dominate at this size), which is why the RTO above is a range.

The drill is repeatable: rerun it after any change to `deploy/postgres/`, to the Postgres base image or to WAL-G's version, and paste the new numbers here.

## The key

- **What it is.** 32 random bytes as 64 hex characters, in a file. It encrypts every base backup and WAL segment. R2 and anyone who gets the bucket see only ciphertext.
- **Who holds it.** You, the owner. It is made once (production step 3) and lives in exactly three places: the file on the host (`/etc/encomendo/walg.key`, uid 999, mode 0400), a copy in your password manager, and a second copy offline and away from the host (a printed page or a USB stick in another place). **Lose the host and both copies, and every backup is unreadable.** Losing the host alone loses nothing; that is what the copies are for.
- **Where it must never be.** The repository, `deploy/.env.prod`, GitHub secrets or variables, chat, a ticket, a log. A GitHub secret would also hand it to every workflow.
- **Rotation.** WAL-G cannot re-encrypt old backups. To rotate: make a new key, set `BACKUP_S3_PREFIX` to a new prefix (`s3://encomendo-backups/production-2`), deploy (the sidecar takes a first base backup at once), and keep the old key file until the old prefix has expired from the bucket (15 days). Restoring from the old prefix in that time needs the old key.

## In production: what you do, in order

Do these once, before the release that carries them, and before the first real data. They need the Cloudflare dashboard and the host; none of them is in the repository. (The R2 wording follows the dashboard as of this writing; if a menu moved, the names of the settings are what to look for.)

1. **The bucket.** R2 > Create bucket > `encomendo-backups`. Keep it private; no public access, no custom domain.
2. **The bucket's retention.** On the bucket's Settings:
   - **Bucket lock rule**: add a rule on the whole bucket (no prefix) that keeps objects for **14 days**. While an object is younger than that, no one can delete or overwrite it, with any token.
   - **Object lifecycle rule**: add a rule on the whole bucket that **deletes objects 15 days after they were uploaded**.
   - The extra day is deliberate: the oldest base backup you need for a restore at the edge of the 14 days is a little older than the target.
3. **The key.** On the host:
   ```bash
   sudo install -d -m 0755 /etc/encomendo
   openssl rand -hex 32 | sudo tee /etc/encomendo/walg.key >/dev/null
   sudo chown 999:999 /etc/encomendo/walg.key && sudo chmod 400 /etc/encomendo/walg.key
   sudo sha256sum /etc/encomendo/walg.key   # write this down next to each copy, to tell them apart
   ```
   Then copy the file's content into your password manager and onto the offline copy, **before anything else uses it**. Check a copy against the checksum.

   Two cautions about that file. **uid 999 on the host is often a real system account** (on some distributions `systemd-coredump` or similar), and Docker compose secrets are plain bind mounts, so whatever owns uid 999 on the host can read the key. Run `getent passwd 999` first: if it names an account, either pick a uid that is free on the host and run the `postgres` and `backup` services with it (`user:` in the compose file, and the same uid for the volume's owner), or accept that account as a reader. And a bind-mounted file is only as private as the host's own file permissions and root: anyone with root on the host can read the key, as they could read `.env.prod`.
4. **The tokens.** R2 > Manage API tokens, two tokens, both with "Apply to specific buckets only": `encomendo-backups`. Not the photos' token and not an account-wide one.
   - **Object Read & Write**: the one the stack writes with (`BACKUP_ACCESS_KEY` and `BACKUP_SECRET_KEY`).
   - **Object Read only**: for restores (step 11), so a scratch restore never holds write access to the production prefix. `archive_mode=off` on the scratch server is then a second guard, not the only one.

   Save each Access Key ID and Secret Access Key (shown once) and the account's S3 endpoint.
5. **The role's password and the env file.** In `deploy/.env.prod` (from `prod.env.example`): `ENCOMENDO_BACKUP_PASSWORD` (`openssl rand -hex 24`), `BACKUP_S3_PREFIX=s3://encomendo-backups/production`, `BACKUP_ENDPOINT=https://<account id>.r2.cloudflarestorage.com`, `BACKUP_ACCESS_KEY`, `BACKUP_SECRET_KEY`, `WALG_KEY_FILE=/etc/encomendo/walg.key`. `make prod-config` checks that every one is set.
6. **Check the lock and the lifecycle rule really work**, since the drill cannot: after the first backup (step 8), try to delete one object with the **backup token** (for example with `aws s3 rm` against the endpoint, or from the dashboard with a test object younger than 14 days). It must be refused. Do not use a real backup object if you are unsure; upload a throwaway object under another prefix with the same token first and try to delete that.
7. **The role, if the database already exists.** `init-prod.sh` creates `encomendo_backup` only on an empty volume. On an existing database run once, as the superuser, replacing the password with the one from the env file:
   ```bash
   docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec -T postgres \
     psql -v ON_ERROR_STOP=1 -U postgres -d postgres <<'SQL'
   CREATE ROLE encomendo_backup LOGIN NOSUPERUSER NOREPLICATION NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
   GRANT pg_read_all_settings TO encomendo_backup WITH INHERIT TRUE;
   GRANT EXECUTE ON FUNCTION pg_backup_start(text, boolean), pg_backup_stop(boolean) TO encomendo_backup;
   GRANT CONNECT ON DATABASE encomendo TO encomendo_backup;
   SQL
   docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml exec postgres \
     psql -U postgres -d postgres -c '\password encomendo_backup'
   ```
   The password is typed, so it does not reach the server's log.
8. **Deploy.** Release the version that carries the image (`{IMAGE_REPO}/postgres`; it is published by the release workflow once the workflow PR has merged, never by pushing an image built by hand), then `pull` and `up -d`. On a **new** host that is all: a new volume is made with the builtin `C.UTF-8` locale (`POSTGRES_INITDB_ARGS`), so text sorts by code point, as on the Alpine image that development and CI use.

   On a host whose data volume came from the old Alpine image, the volume keeps its old locale, and its text indexes were built by Alpine's musl, which orders text differently from this image's glibc. **Until they are rebuilt, a unique index on text (`tenants.slug`, the `citext` emails, `lower(name)`) can be wrong, and a duplicate can get in.** So nothing but Postgres may run before the rebuild. Back up the old volume's files first (a `tar` of it): this is the one risky step. `<project>` is `COMPOSE_PROJECT_NAME`.
   ```bash
   compose="docker compose --env-file deploy/.env.prod -f deploy/docker-compose.prod.yml"
   $compose down                                                     # everything, API and worker included
   docker run --rm -v <project>_postgres-data:/data alpine chown -R 999:999 /data
   $compose up -d postgres                                           # Postgres only: no migrate, api, worker or sidecar yet
   $compose exec postgres psql -U postgres -d encomendo -c 'REINDEX DATABASE encomendo'
   $compose exec postgres pg_amcheck -U postgres -d encomendo --heapallindexed --install-missing   # optional: checks every index against its table (installs the amcheck extension)
   $compose exec postgres psql -U postgres -c 'ALTER DATABASE encomendo REFRESH COLLATION VERSION'
   $compose up -d                                                    # now the rest
   ```
   `REINDEX` fails loudly if the data already holds a duplicate (two stores with one slug, two accounts with one email): fix those rows, rerun it, and only then start the rest. The old volume's databases keep libc `en_US.utf8`, which under glibc sorts text differently from CI's byte order, so an `ORDER BY` on text that has no `COLLATE` may come out in another order than the tests expect; that is the reason new volumes use `C.UTF-8` and the pt-BR sorting is a collation that is asked for by name.
9. **See the first backup.** `docker compose ... logs -f backup` shows `base backup finished` within a minute or two. Then run `scripts/backup-status.sh`: it must exit 0.
10. **Run the drill on the host**, so the image is proven there: `scripts/backup-drill.sh` (it uses its own project and a throwaway key and bucket; it touches nothing real). It needs a clone of the repository and builds the API image, a few minutes the first time.
11. **Restore the real backup once, into a scratch container**, to measure the real RTO and to prove the key, the token and the bucket work together. Use the **read-only** token of step 4, and pass it in a file, never as `-e NAME=value` (a value on the command line shows in `ps`, `/proc` and `docker inspect`). Make `restore.env` yourself, outside the repository, readable by you only, and delete it after:
    ```bash
    (umask 077; cat > ~/restore.env) <<'EOF'
    WALG_S3_PREFIX=s3://encomendo-backups/production
    AWS_ENDPOINT=https://<account id>.r2.cloudflarestorage.com
    AWS_REGION=auto
    AWS_ACCESS_KEY_ID=<the read-only token's id>
    AWS_SECRET_ACCESS_KEY=<the read-only token's secret>
    WALG_LIBSODIUM_KEY_PATH=/run/secrets/walg_key
    WALG_LIBSODIUM_KEY_TRANSFORM=hex
    EOF
    docker volume create restore-check
    docker run --rm --user postgres --env-file ~/restore.env -v restore-check:/var/lib/postgresql/data \
      -v /etc/encomendo/walg.key:/run/secrets/walg_key:ro \
      --entrypoint bash <the postgres image of this release> -c '
        time wal-g backup-fetch "$PGDATA" LATEST
        touch "$PGDATA/recovery.signal"
        echo "restore_command = '"'"'wal-g wal-fetch %f %p'"'"'" >> "$PGDATA/postgresql.auto.conf"'
    ```
    Then start the scratch server on the same volume with the same `--env-file` and key mount, **with `-c archive_mode=off`** and no published port (the read-only token already cannot write into the production prefix; this is the second guard), wait for `pg_is_in_recovery()` to turn false, and look: `goose_db_version`, the order counts, the newest order's time. Delete the container and the volume. Write the real times in the table above. Do this again every quarter, and after any change to the image.
12. **Set the two alerts** (next section).

## The alerts

`scripts/backup-status.sh` prints both numbers and exits 1 when one alert fires (2 if it could not run). Run it every 5 minutes from cron on the host and notify on a nonzero exit; also use a dead-man's switch (a service that alerts when it has *not* heard from the cron job, for example Healthchecks.io), because a dead host, a stopped sidecar or a broken cron all look like silence.

| Alert | Fires when | Means | First look |
| --- | --- | --- | --- |
| **Backup age** | the last successful base backup is older than 26 hours (or none ever) | The nightly job is failing or the sidecar is down | `docker compose ... logs backup`: the token, the bucket, the key file's owner, the role's password |
| **WAL age** | a closed WAL segment has waited more than 15 minutes to be archived, or the last archive attempt failed | Archiving stopped: Postgres' disk will fill with unarchived WAL, and the RPO is growing | `docker compose ... logs postgres`: `archive command failed`; the same causes, plus the bucket lock (below) |

An idle database makes no WAL, so "no recent archive" alone is not an alert: the check looks for a segment that is waiting, and for a failed attempt newer than the last success.

**The bucket lock and a retried upload.** The lock forbids overwriting an object younger than 14 days. If an upload reaches R2 but the answer is lost, Postgres retries the same segment. The image sets `WALG_PREVENT_WAL_OVERWRITE=true`, so WAL-G finds the segment already there, sees the same content and reports success instead of writing again. If the content differs it fails on purpose (two servers archiving into one prefix), and the WAL alert fires. The drill runs with the setting on; the lock itself is only checked by hand on R2 (production step 6).

## Why the image is Debian

WAL-G's release binaries are glibc programs (interpreter `/lib64/ld-linux-x86-64.so.2`). On `postgres:17-alpine` the binary fails to start with "required file not found" (checked against v3.0.10). Building WAL-G from source on musl would put a Go toolchain and an unreviewed build into the image, so `deploy/postgres/Dockerfile` is `postgres:17` (Debian 13), pinned by digest, with WAL-G v3.0.10 pinned by version and SHA-256 (`5dac31ca…2fa4`, the Ubuntu 22.04 amd64 asset, the oldest glibc offered, which runs on this image's). The major version stays 17, so the data format is unchanged. The costs: the image is about 350 MB bigger, and a volume from the Alpine image needs the owner change and a `REINDEX` (production step 8). Development and CI keep `postgres:17-alpine`; only the drill and production run the backup image.

**The pins get no automatic updates.** The base image's digest and WAL-G's version and checksum are fixed in `deploy/postgres/Dockerfile`. Dependabot's `docker` entry watches `/deploy` only, and it does not look inside `deploy/postgres/`, so this Dockerfile is not covered; the workflow PR adds a `docker` entry for `/deploy/postgres`. Until then, and after, bump them on purpose: Postgres minor releases and WAL-G releases carry security fixes. After each bump run `scripts/backup-drill.sh`, and paste the new numbers into the table above.
