#!/usr/bin/env python3
"""Measure code-only ISSUE-177 changes on a disposable current-schema history.

Run prepare, then phase with baseline/candidate/candidate/baseline binaries.
Each phase uses the same immutable fixture copied to a fresh directory.
"""
import argparse
import json
import platform
import random
import re
import shutil
import sqlite3
import subprocess
import time
import urllib.request
from pathlib import Path

from roadmap05_fixture import register_functions
from validate_multiuser import Server, WEB, scrobble


def isolated(fixture, revision, output):
    """Measure novelty SQL at either the baseline revision or the working tree (Python driver)."""
    results = {'sqlite': sqlite3.sqlite_version, 'revision': revision, 'queries': {}}
    with sqlite3.connect(f'file:{fixture / "tunetrail.db"}?mode=ro', uri=True) as conn:
        for name, file, method in [('new_tracks', 'track.go', 'CountNewTracks'),
                                   ('new_albums', 'album.go', 'CountNewAlbums')]:
            path = 'internal/db/sqlite/' + file
            source = (Path(path).read_text() if revision == 'worktree' else
                      subprocess.check_output(['git', 'show', revision + ':' + path], text=True))
            body = source.split('func (s *Sqlite) ' + method, 1)[1].split('\n}', 1)[0]
            query = re.search(r'`([^`]+)`', body)[1].strip()
            scoped = 'WITH listens AS (SELECT * FROM main.listens WHERE profile_id=1) ' + query
            args = [1672531200, 1704067199]
            if query.count('?') == 5:
                args += [1672531200, 1, 1]
            results['queries'][name] = {'sql': scoped, 'params': args,
                'plan': [row[3] for row in conn.execute('EXPLAIN QUERY PLAN ' + scoped, args)],
                'value': conn.execute(scoped, args).fetchall(),
                'samples_ms': measure(lambda: conn.execute(scoped, args).fetchall(), 40)}
    output.write_text(json.dumps(results, indent=2) + '\n')


def measure(call, n, warmups=None):
    """Consume responses, warm three times and retain every measured sample."""
    for _ in range(3):
        start = time.perf_counter()
        call()
        if warmups is not None:
            warmups.append(1000 * (time.perf_counter() - start))
    samples = []
    for _ in range(n):
        start = time.perf_counter()
        call()
        samples.append(1000 * (time.perf_counter() - start))
    return samples


def prepare(binary, root):
    """Seed the current schema with the 092 catalog sizes and profile distribution."""
    root.mkdir(parents=True, exist_ok=False)
    server = Server(binary, root)
    try:
        server.start()
    finally:
        server.stop()
    with register_functions(sqlite3.connect(root / 'tunetrail.db')) as c:
        c.execute('PRAGMA foreign_keys=ON')
        for i in (2, 3, 4):
            c.execute("INSERT INTO users(id,username,role,password,status) VALUES(?,?,'user',X'','pending')", (i, f'bench{i}'))
            c.execute('INSERT INTO listening_profiles(id,user_id,slug,display_name,created_at) VALUES(?,?,?,?,0)', (i, i, f'bench{i}', f'Bench {i}'))
        c.execute("UPDATE listening_profiles SET slug='bench1',created_at=0 WHERE id=1")
        c.execute("INSERT INTO api_keys(key,profile_id,created_at,label) VALUES('fixture-api',1,0,'fixture')")
        for i in range(1, 601):
            c.execute('INSERT INTO artists(id) VALUES(?)', (i,))
            c.execute("INSERT INTO artist_aliases VALUES(?,?,'fixture',1)", (i, f'Artist {i:04}'))
        for i in range(1, 1504):
            c.execute('INSERT INTO releases(id) VALUES(?)', (i,))
            c.execute("INSERT INTO release_aliases VALUES(?,?,'fixture',1)", (i, f'Album {i:04}'))
            c.execute('INSERT INTO artist_releases VALUES(?,?,1)', ((i-1) % 600+1, i))
        for i in range(1, 9019):
            c.execute('INSERT INTO tracks(id,release_id,duration) VALUES(?,?,?)', (i, (i-1)//6+1, 100+i % 390))
            c.execute("INSERT INTO track_aliases VALUES(?,?,'fixture',1)", (i, f'Track {i:05}'))
            c.execute('INSERT INTO artist_tracks VALUES(?,?,1)', (((i-1)//6) % 600+1, i))
            if i % 4 == 1:
                c.execute('INSERT INTO artist_tracks VALUES(?,?,0)', (((i-1)//6+1) % 600+1, i))
        rng = random.Random(133)
        now = int(time.time())
        latest = 1514764802 + 999999 * (6*365*86400//1000000)
        shift = now-86400-latest
        def rows():
            for i in range(1000000):
                stamp = 1514764802+i*(6*365*86400//1000000)
                if stamp > latest-14*86400:
                    stamp += shift
                yield i % 3+1, rng.randrange(1, 9001), stamp
        c.executemany("INSERT INTO listens(profile_id,track_id,listened_at,client) VALUES(?,?,?,'fixture')", rows())
        c.commit()
        c.execute('PRAGMA wal_checkpoint(TRUNCATE)')
        counts = dict(c.execute('SELECT profile_id,count(*) FROM listens GROUP BY profile_id'))
        assert sum(counts.values()) == 1000000
        assert c.execute('PRAGMA foreign_key_check').fetchall() == []
        (root / 'fixture.json').write_text(json.dumps({'profiles': counts, 'seed': 133, 'now': now, 'catalog': [600,1503,9018]}))


def phase(binary, fixture, output, reverse, only, samples):
    """Measure complete HTTP requests and verify serial POSTs on a fresh copy."""
    directory = output.parent / (output.stem + '-db')
    directory.mkdir(exist_ok=False)
    shutil.copyfile(fixture / 'tunetrail.db', directory / 'tunetrail.db')
    with sqlite3.connect(directory / 'tunetrail.db') as conn:
        conn.execute('UPDATE listening_profiles SET ingest_review=0 WHERE id=1')
    server = Server(binary, directory, environment={'TZ':'UTC','TUNETRAIL_FORCE_TZ':'UTC','TUNETRAIL_LOG_LEVEL':'error'})
    routes = {'stats_all':WEB+'/profiles/bench1/stats?period=all_time',
              'top_tracks':'/apis/listenbrainz/1/stats/user/bench1/recordings?range=all_time&count=25',
              'top_albums':'/apis/listenbrainz/1/stats/user/bench1/releases?range=all_time&count=25',
              'top_artists':'/apis/listenbrainz/1/stats/user/bench1/artists?range=all_time&count=25',
              'activity':'/apis/listenbrainz/1/stats/user/bench1/listening-activity?range=all_time',
              'rewind_api':WEB+'/profiles/bench1/summary?year=2023',
              'rewind_html':'/bench1/rewind?year=2023',
              'home_all':'/bench1?period=all_time', 'home_week':'/bench1?period=week'}
    result = {'machine':platform.platform(), 'fixture':json.loads((fixture/'fixture.json').read_text()), 'binary':str(binary), 'reverse':reverse,'http':{}}
    try:
        try:
            server.start()
        except RuntimeError:
            # Large current-schema fixtures can need more than the helper's 30-second startup budget.
            if server.process is None or server.process.poll() is not None:
                raise
            deadline = time.monotonic() + 600
            while True:
                if server.process.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError('benchmark server did not become ready')
                try:
                    server.request('GET', WEB + '/health')
                    break
                except OSError:
                    time.sleep(.1)
        def get(route):
            with urllib.request.urlopen(server.origin+route, timeout=600) as response:
                return response.read()
        for name, route in (list(routes.items())[::-1] if reverse else routes.items()):
            if only and name not in only.split(','):
                continue
            warmups = []
            result['http'][name] = measure(lambda: get(route), samples, warmups)
            result.setdefault('warmups_ms', {})[name] = warmups
            print(name, max(result['http'][name]), flush=True)
            output.write_text(json.dumps(result, indent=2)+'\n')
        stamp = int(time.time())-30*86400
        offset = 0
        def write():
            nonlocal offset
            offset += 1
            server.request('POST', '/apis/listenbrainz/1/submit-listens', scrobble(stamp+offset*4), token='fixture-api')
        result['post'] = measure(write,100)
        deadline = time.monotonic() + 30
        while True:
            with sqlite3.connect(directory/'tunetrail.db') as c:
                written = c.execute('SELECT count(*) FROM listens WHERE profile_id=1 AND listened_at BETWEEN ? AND ?', (stamp,stamp+offset*4)).fetchone()[0]
            if written == offset or time.monotonic() >= deadline:
                break
            time.sleep(.05)
        with sqlite3.connect(directory/'tunetrail.db') as c:
            result['written'] = c.execute('SELECT count(*) FROM listens WHERE profile_id=1 AND listened_at BETWEEN ? AND ?', (stamp,stamp+offset*4)).fetchone()[0]
            result['post_requests'] = offset
            result['db_bytes'] = c.execute('PRAGMA page_count').fetchone()[0]*c.execute('PRAGMA page_size').fetchone()[0]
        output.write_text(json.dumps(result,indent=2)+'\n')
        assert result['written'] == offset, (result['written'], offset)
    finally:
        server.stop()


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['prepare','phase','isolated'])
    parser.add_argument('--binary',type=Path,required=True)
    parser.add_argument('--fixture',type=Path,required=True)
    parser.add_argument('--output',type=Path)
    parser.add_argument('--reverse',action='store_true')
    parser.add_argument('--only', help='comma-separated HTTP operations (default: all)')
    parser.add_argument('--samples',type=int,default=40)
    parser.add_argument('--revision',default='worktree')
    args = parser.parse_args()
    if args.action == 'prepare':
        prepare(args.binary,args.fixture)
    elif args.action == 'isolated':
        isolated(args.fixture,args.revision,args.output)
    else:
        phase(args.binary,args.fixture,args.output,args.reverse,args.only,args.samples)
