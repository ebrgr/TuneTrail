#!/usr/bin/env python3
"""Verify independent v2-to-current legacy migrations and the Go/API journeys after them.

Formerly validate_migration_030.py; the migrate() and route_matrix() helpers come
from the historical validate_migration_025.py, reduced to the Go interface.
"""
import argparse
import contextlib
import hashlib
import json
import sqlite3
import tempfile
import urllib.error
import urllib.request
from pathlib import Path

from roadmap06_fixture import FIXTURE_PASSWORD_HASH
from validate_admin_webui import validate as validate_admin
import admin_actions as actions
from validate_multiuser import LATEST_SCHEMA_VERSION, Server, WEB, LBZ, create_legacy, snapshot, validate_journey
from validate_schema_refusal import check, connect, copy_components


def accounts(path):
    """Check required ownership, uniqueness and public defaults after the upgrade."""
    check(path, LATEST_SCHEMA_VERSION)
    with connect(path) as conn:
        assert conn.execute('SELECT COUNT(*) FROM listening_profiles WHERE user_id IS NULL OR require_login<>0').fetchone() == (0,)
        assert conn.execute("SELECT COUNT(*) FROM users WHERE role='admin' AND status='active'").fetchone()[0] > 0
        assert conn.execute('SELECT COUNT(*) FROM users u WHERE NOT EXISTS(SELECT 1 FROM listening_profiles p WHERE p.user_id=u.id)').fetchone() == (0,)
        assert conn.execute('SELECT COUNT(*) FROM listening_profiles').fetchone() == conn.execute('SELECT COUNT(DISTINCT user_id) FROM listening_profiles').fetchone()


class NoRedirect(urllib.request.HTTPRedirectHandler):
    """Keep redirects observable instead of following them automatically."""
    def redirect_request(self, *_):
        return None


def http(server, method, path):
    """Read a local route and retain status, headers and body for the matrix."""
    req = urllib.request.Request(server.origin + path, method=method)
    try:
        response = urllib.request.build_opener(NoRedirect()).open(req, timeout=10)
    except urllib.error.HTTPError as err:
        response = err
    with response:
        return response.status, response.headers, response.read()


def migrate(binary, root, name, stack, wal=False):
    """Start one independently created legacy database and verify its migration."""
    directory = root / name
    directory.mkdir()
    database = directory / 'koito.db'
    create_legacy(database, FIXTURE_PASSWORD_HASH.encode('ascii'))
    if wal:
        # A committed row that exists only in the WAL must survive the snapshot.
        legacy_conn = sqlite3.connect(database)
        stack.callback(legacy_conn.close)
        assert legacy_conn.execute('PRAGMA journal_mode=WAL').fetchone()[0] == 'wal'
        legacy_conn.execute("INSERT INTO listens(track_id,listened_at,user_id,client) VALUES(1,1700000001,1,'fictional-wal')")
        legacy_conn.commit()
        assert Path(str(database)+'-wal').exists(), 'committed WAL was not present'
    before = snapshot(database)
    with contextlib.closing(sqlite3.connect(database)) as conn:
        assert conn.execute('SELECT MAX(version_id) FROM goose_db_version WHERE is_applied=1').fetchone() == (2,)
    server = Server(binary, directory, environment={'TUNETRAIL_FORCE_TZ': 'UTC'})
    stack.callback(server.stop)
    server.start()
    after = snapshot(directory / "tunetrail.db")
    assert all(after[table] == digest for table, digest in before.items()), 'legacy columns changed during migration'
    backups = list(directory.glob('koito.db.pre-tunetrail-*.bak'))
    assert len(backups) == 1 and snapshot(backups[0]) == before, 'missing or incorrect v2 backup'
    restore_backup(binary, root / (name + '-restore'), backups[0], before)
    check(directory / 'tunetrail.db', LATEST_SCHEMA_VERSION)
    assert server.request('GET', WEB + '/profiles/default/stats?period=all_time')['listen_count'] == (2 if wal else 1)
    assert server.request('GET', LBZ + '/validate-token', token='legacy-validation-token')['valid'] is True
    server.legacy_hashes = before
    return server


def removed_relay_upgrade(binary, directory):
    """Upgrade Koito with ignored relay variables and preserve a saved relay on restart."""
    directory.mkdir()
    create_legacy(directory / 'koito.db', FIXTURE_PASSWORD_HASH.encode('ascii'))
    environment = {
        'TUNETRAIL_ENABLE_LBZ_RELAY': 'true',
        'KOITO_ENABLE_LBZ_RELAY': 'false',
        'KOITO_LBZ_RELAY_URL': 'https://legacy.invalid/1',
        'TUNETRAIL_LBZ_RELAY_TOKEN_FILE': str(directory / 'missing-secret'),
    }
    server = Server(binary, directory, environment=environment)
    try:
        server.start()
        server.login()
        assert b'Not configured' in server.request('GET', actions.relay_page(server, 'default'), admin=True)
        database = directory / 'tunetrail.db'
        with sqlite3.connect(database) as conn:
            assert conn.execute('SELECT count(*) FROM relay_destinations WHERE url IS NOT NULL').fetchone() == (0,)
            assert conn.execute('SELECT count(*) FROM legacy_relay_binding').fetchone() == (0,)
        actions.relay(server, 'default', 'save', {'url': 'https://saved.invalid/1', 'token': 'fictional-saved-token'})
        with sqlite3.connect(database) as conn:
            saved = conn.execute('SELECT profile_id,url,token,config_version,awaiting_approval FROM relay_destinations WHERE url IS NOT NULL').fetchall()
        assert len(saved) == 1
        server.stop()
        server.start()
        server.login()
        card = server.request('GET', actions.relay_page(server, 'default'), admin=True)
        assert b'<strong>On</strong>' in card and b'https://saved.invalid/1' in card
        with sqlite3.connect(database) as conn:
            assert conn.execute('SELECT profile_id,url,token,config_version,awaiting_approval FROM relay_destinations WHERE url IS NOT NULL').fetchall() == saved
            assert conn.execute('SELECT count(*) FROM legacy_relay_binding').fetchone() == (0,)
        server.stop()
        log = (directory / 'server.log').read_text()
        for name in environment:
            assert name in log, f'missing warning for {name}'
        assert 'fictional-saved-token' not in log
    finally:
        server.stop()


def restore_backup(binary, directory, backup, before):
    """Restore an independent v2 database and verify its history after startup."""
    check(backup, 2)
    assert backup.stat().st_mode & 0o777 == 0o600
    directory.mkdir(mode=0o700)
    legacy = directory / 'koito.db'
    copy_components(backup, legacy)
    assert snapshot(legacy) == before
    server = Server(binary, directory)
    try:
        server.start()
        target = directory / 'tunetrail.db'
        check(target, LATEST_SCHEMA_VERSION)
        after = snapshot(target)
        restored = {table: after[table] for table in before}
        assert restored == before
        return restored
    finally:
        server.stop()


def validate_copy(binary, source, root):
    """Copy the sample before opening SQLite and report only aggregate results."""
    work = root / 'sample'
    work.mkdir(mode=0o700)
    legacy = work / 'koito.db'
    copy_components(source, legacy)
    check(legacy, 2)
    before = snapshot(legacy)
    with contextlib.closing(sqlite3.connect(legacy)) as conn:
        # Count rows independently of the per-table digest comparisons.
        counts = {table: conn.execute(f'SELECT COUNT(*) FROM "{table}"').fetchone()[0]
                  for table in before}
    with contextlib.ExitStack() as stack:
        server = Server(binary, work)
        stack.callback(server.stop)
        server.start()
        target = work / 'tunetrail.db'
        accounts(target)
        with contextlib.closing(sqlite3.connect(target)) as conn:
            for table in ('listens', 'api_keys'):
                assert conn.execute(
                    f'SELECT COUNT(*) FROM "{table}" WHERE profile_id IS NOT user_id'
                ).fetchone() == (0,), f'legacy profile association changed in {table}'
        snapshot_after = snapshot(target)
        after = {table: snapshot_after[table] for table in before}
        assert after == before
        backup, = work.glob('koito.db.pre-tunetrail-*.bak')
        restored = restore_backup(binary, root / 'sample-restore', backup, before)
        server.stop()
        stable = snapshot(target)
        server.start()
        server.stop()
        check(target, LATEST_SCHEMA_VERSION)
        assert snapshot(target) == stable
    # Fold the independently measured table digests into one digest per database.
    digests = [hashlib.sha256(json.dumps(rows, sort_keys=True).encode()).hexdigest()
               for rows in (before, after, restored)]
    return {'from': 2, 'to': LATEST_SCHEMA_VERSION, 'preserved_counts': counts,
            'source_digest_sha256': digests[0], 'migrated_digest_sha256': digests[1],
            'restored_digest_sha256': digests[2]}


def route_matrix(server):
    """Check actual method, content and authentication behavior after migration."""
    rows = []
    for path, expected in [('/',200), ('/default',200), ('/admin',200), ('/favicon.svg',200),
                           ('/public/yuu.jpg',200), ('/apis/tunetrail/v1/profiles',200),
                           ('/apis/tunetrail/v1/health',200), ('/web-assets/ui.css',200),
                           ('/theme-helper',404), ('/assets/not-a-real-file.js',404),
                           ('/default/not-a-real-page',404), ('/listens',302)]:
        for method in ('GET','HEAD'):
            status, headers, body = http(server, method, path)
            assert status == expected, (method,path,status,expected)
            if method == 'HEAD': assert not body, path
            if path == '/' and method == 'GET':
                assert b'data-assets="/web-assets"' in body
            if path == '/favicon.svg': assert 'image/svg+xml' in headers.get('Content-Type','')
            if path == '/web-assets/ui.css' and method == 'GET':
                assert b'data-assets="/web-assets"' not in body
                assert 'text/css' in headers.get('Content-Type','')
            if path == '/listens': assert headers.get('Location') == '/default/listens'
            rows.append({'method':method,'path':path,'status':status,'content_type':headers.get('Content-Type','').split(';')[0]})
    status, _, _ = http(server, 'POST', '/admin/profile/create')
    assert status in (401,403), ('unauthorized profile create',status)
    rows.append({'method':'POST','path':'/admin/profile/create','status':status,'actor':'visitor'})
    return rows


def main():
    """Use independent v2 databases, including a committed WAL snapshot."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--source-v2', type=Path, help='Copy and verify an additional v2 database')
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix='tunetrail-migration-') as tmp, contextlib.ExitStack() as stack:
        root, binary = Path(tmp), args.binary.resolve(strict=True)
        if args.source_v2:
            print(json.dumps(validate_copy(binary, args.source_v2, root), sort_keys=True))
        removed_relay_upgrade(binary, root / 'removed-relay')
        web = migrate(binary, root, 'web', stack)
        matrix = route_matrix(web)
        admin = migrate(binary, root, 'admin', stack)
        validate_admin(admin)
        api = migrate(binary, root, 'api-wal', stack, wal=True)
        validate_journey(api)
        for server in (web, admin, api):
            with contextlib.closing(sqlite3.connect(server.directory / 'tunetrail.db')) as conn:
                assert conn.execute('PRAGMA integrity_check').fetchall() == [('ok',)]
                assert not conn.execute('PRAGMA foreign_key_check').fetchall()
        print(json.dumps({'migrations':3, 'wal': 'ok', 'backup_restore': 'ok', 'route_checks':len(matrix), 'admin_forms':'ok', 'api':'ok', 'integrity':'ok'}))


if __name__ == '__main__':
    main()
