# Postgres 17 with WAL-G, for continuous backups to an S3 bucket (R2 in
# production, Silo in the restore drill). Docs: docs/operations/backup-restore.md.
#
# Debian, not Alpine, on purpose. WAL-G's release binaries are linked against
# glibc (interpreter /lib64/ld-linux-x86-64.so.2): on postgres:17-alpine the
# binary does not even start ("required file not found", checked against
# v3.0.10). Building WAL-G from source on musl would put a toolchain and an
# unreviewed build in the image, so the base is the Debian image of the same
# major version. The data format is the same inside major 17.
#
# The base is pinned by digest (the tag is only a label for people); bump both
# together, then rebuild and run scripts/backup-drill.sh.
FROM postgres:17@sha256:97fb53376be3e4fb1a8a61421daa69dcc3bf2fa39bda3259f5245f9a455af1a9

# WAL-G is pinned by version and by the SHA-256 of the release tarball. The
# Ubuntu 22.04 build is the oldest glibc (2.35) offered, and runs on this
# image's glibc 2.41. The binary carries libsodium inside; no package is
# installed.
ARG WALG_VERSION=v3.0.10
ARG WALG_SHA256=5dac31ca337fda10a0e22cf722ee751cd64d4b972fb99fe3cedac1f73f5a2fa4
ADD --checksum=sha256:${WALG_SHA256} \
    https://github.com/wal-g/wal-g/releases/download/${WALG_VERSION}/wal-g-pg-22.04-amd64.tar.gz \
    /tmp/wal-g.tar.gz
RUN tar -xzOf /tmp/wal-g.tar.gz > /usr/local/bin/wal-g \
 && chmod 0755 /usr/local/bin/wal-g \
 && rm /tmp/wal-g.tar.gz \
 && wal-g --version

# Settings that never change between environments. The bucket, its endpoint,
# its token and where the encryption key file is mounted come from the compose
# file: the key is a Docker secret file, never a variable, so it cannot show
# up in `docker inspect`, `env` or a log.
#
# WALG_PREVENT_WAL_OVERWRITE: a segment that is already in the bucket is not
# uploaded again (and it is an error if its content differs). That makes a
# retry after a lost answer succeed instead of hitting the bucket lock, which
# refuses to overwrite an object younger than 14 days.
ENV WALG_COMPRESSION_METHOD=zstd \
    WALG_PREVENT_WAL_OVERWRITE=true \
    AWS_S3_FORCE_PATH_STYLE=true

COPY postgresql.backup.conf /etc/postgresql/postgresql.backup.conf
COPY backup-loop.sh backup-status.sh /usr/local/bin/

# The sidecar's own state (the time of its last success). A named volume
# mounted here inherits this owner.
RUN chmod 0755 /usr/local/bin/backup-loop.sh /usr/local/bin/backup-status.sh \
 && mkdir -p /var/lib/backup && chown postgres:postgres /var/lib/backup

# The stock image's entrypoint and command, with our settings file.
CMD ["postgres", "-c", "config_file=/etc/postgresql/postgresql.backup.conf"]
