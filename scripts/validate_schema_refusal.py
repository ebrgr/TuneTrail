#!/usr/bin/env python3
"""Verify that the server refuses databases of the development versions without changing them.

The databases of the schemas 3 to 33 are built from the archived migration chain, kept as test data,
with rows still pending in the WAL. Each one is offered to the real binary as tunetrail.db and, for
schema 3, also under the upstream name koito.db. This module also holds the helpers that other
migration rehearsals use on disposable copies.
"""
import argparse
import contextlib
import hashlib
import json
from pathlib import Path
import shutil
import sqlite3
import tempfile

from roadmap06_fixture import FIXTURE_PASSWORD_HASH
from validate_multiuser import LATEST_SCHEMA_VERSION, Server, ROOT, create_legacy

CHAIN = ROOT / "internal/db/sqlite/testdata/chain"
LAST_DEVELOPMENT_VERSION = 33
REFUSAL = ("comes from a TuneTrail development version", "left unchanged", "export every profile as JSON",
           "A Koito database at schema 2 upgrades directly")


def connect(path):
    """Open an existing temporary database without implicit creation."""
    return contextlib.closing(sqlite3.connect(path.resolve().as_uri() + '?mode=rw', uri=True))


def check(path, version):
    """Verify migration history, pages, referential integrity and, at the current schema, its mark."""
    with connect(path) as conn:
        assert conn.execute('SELECT MAX(version_id) FROM goose_db_version WHERE is_applied=1').fetchone() == (version,)
        assert conn.execute('PRAGMA integrity_check').fetchall() == [('ok',)]
        assert conn.execute('PRAGMA foreign_key_check').fetchall() == []
        if version < 3:
            return
        # The consolidated schema is told apart from the development versions by its mark (ISSUE-195).
        assert conn.execute('PRAGMA application_id').fetchone() == (0x54545331,)
        # Structures that only intermediate versions had never come back.
        assert conn.execute("""SELECT count(*) FROM sqlite_master WHERE name IN ('legacy_user_profiles',
            'profile_ingest_flags','profile_ingest_review','event_origins','listen_export_order','profile_relays',
            'relay_delivery_gate','relay_sent_archive','ingest_event_details','outbox_details',
            'enrichment_configuration')""").fetchone() == (0,)
        keys = [row[1] for row in conn.execute("PRAGMA table_info(listens)") if row[5]]
        assert keys == ["export_sequence"]
        highest, used = conn.execute("""SELECT coalesce((SELECT max(export_sequence) FROM listens),0),
            coalesce((SELECT seq FROM sqlite_sequence WHERE name='listens'),0)""").fetchone()
        assert used >= highest


def copy_components(source, destination):
    """Copy database and recovery components before making any SQLite connection."""
    for suffix in ('', '-wal', '-shm', '-journal'):
        candidate = Path(str(source) + suffix)
        if candidate.exists():
            shutil.copyfile(candidate, Path(str(destination) + suffix))


def component_hashes(source):
    """Check source bytes without allowing SQLite to open the source."""
    return {suffix: hashlib.sha256(Path(str(source) + suffix).read_bytes()).digest()
            for suffix in ('', '-wal', '-shm', '-journal') if Path(str(source) + suffix).exists()}


def database_files(directory):
    """Hash every database file and backup of a data directory; the shared memory index holds no data."""
    return {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in directory.iterdir()
            if ('.db' in p.name) and not p.name.endswith('-shm') and p.name != '.tunetrail-db.lock'}


def development_database(work, version):
    """Build one development database and return its file and WAL bytes as a crashed server leaves them."""
    path = work / f'chain-{version}.db'
    create_legacy(path, FIXTURE_PASSWORD_HASH.encode('ascii'))
    with contextlib.closing(sqlite3.connect(path, isolation_level=None)) as conn:
        # Stand-ins for the server's SQL functions that the old migrations call.
        conn.create_function('tt_relay_canonical', 1, lambda value: value, deterministic=True)
        conn.create_function('tt_received_artist_names', 1, lambda _: '[]', deterministic=True)
        for migration in sorted(CHAIN.glob('*.sql')):
            number = int(migration.name.split('_', 1)[0])
            if number > version:
                break
            # Schema 31 rebuilt the listens table with foreign keys off.
            conn.execute(f'PRAGMA foreign_keys={"OFF" if number == 31 else "ON"}')
            up = migration.read_text().split('-- +goose Down')[0]
            conn.executescript(f'BEGIN;{up};INSERT INTO goose_db_version(version_id,is_applied) VALUES({number},1);COMMIT;')
        assert conn.execute('PRAGMA journal_mode=WAL').fetchone() == ('wal',)
        conn.execute('PRAGMA wal_autocheckpoint=0')
        conn.execute("CREATE TABLE written_only_in_wal(value TEXT)")
        content, wal = path.read_bytes(), Path(str(path) + '-wal').read_bytes()
    assert wal
    return content, wal


def refuse(binary, directory, name, content, wal):
    """Start the binary on one development database and require an explained, harmless refusal."""
    directory.mkdir(mode=0o700)
    (directory / name).write_bytes(content)
    (directory / (name + '-wal')).write_bytes(wal)
    before = database_files(directory)
    server = Server(binary, directory)
    try:
        server.start()
    except RuntimeError as error:
        assert 'exited' in str(error), error
    else:
        raise AssertionError(f'{name} was accepted')
    finally:
        server.stop()
    log = (directory / 'server.log').read_text()
    for text in REFUSAL:
        assert text in log, (text, log[-2000:])
    assert database_files(directory) == before, 'a refused database was modified, backed up or replaced'


def main():
    """Refuse every development version, using disposable directories only."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', type=Path, required=True)
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix='tunetrail-refusal-') as tmp:
        root, refused = Path(tmp), []
        for version in range(3, LAST_DEVELOPMENT_VERSION + 1):
            content, wal = development_database(root, version)
            names = ('tunetrail.db', 'koito.db') if version == 3 else ('tunetrail.db',)
            for name in names:
                refuse(binary, root / f'{version}-{name}', name, content, wal)
                refused.append(f'{version} {name}')
        print(json.dumps({'result': 'PASS', 'refused': len(refused), 'current_schema': LATEST_SCHEMA_VERSION}))


if __name__ == '__main__':
    main()
