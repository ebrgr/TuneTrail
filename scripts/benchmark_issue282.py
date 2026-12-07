#!/usr/bin/env python3
"""Compare main and ISSUE-282 on an identical million-listen, half-undated profile.

Usage: --baseline-root /path/to/main --baseline /path/main-bin --candidate /path/bin
       --directory /absolute/disposable-directory --output /absolute/evidence-directory
No production data, schema changes, network services or index additions are used.
"""
import argparse
import json
import shutil
import sqlite3
import statistics
import time
from pathlib import Path

from benchmark_issue177 import prepare, measure
import validate_multiuser as validation


def run(binary, root, fixture, directory, output):
    """Use each revision's assets and retain cold and warm request timings."""
    directory.mkdir(exist_ok=True)
    shutil.copyfile(fixture / 'tunetrail.db', directory / 'tunetrail.db')
    server = validation.Server(binary, directory, environment={
        'TUNETRAIL_WEB_DIR': str(root / 'assets'),
        'TUNETRAIL_LANGS_DIR': str(root / 'langs'),
        'TZ': 'UTC', 'TUNETRAIL_FORCE_TZ': 'UTC', 'TUNETRAIL_LOG_LEVEL': 'error',
        'TUNETRAIL_ENRICHMENT_ENABLED': 'false'})
    result = {}
    try:
        try:
            server.start()
        except RuntimeError:
            # A million-row fixture may exceed the standard helper's startup budget.
            deadline = time.monotonic() + 600
            while True:
                if server.process.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError('Benchmark server did not become ready')
                try:
                    server.request('GET', validation.WEB + '/health')
                    break
                except OSError:
                    time.sleep(.2)
        server.login()
        # Health first exposes the cost of an initially empty historical cache.
        for name, route, admin in [('health', '/admin/health?profile=1', True),
                                   ('home_all', '/bench1?period=all_time', False),
                                   ('rewind', '/bench1/rewind?year=2023', False)]:
            warmups = []
            samples = measure(lambda: server.request('GET', route, admin=admin), 7, warmups)
            result[name] = {'cold_and_warmup_ms': warmups, 'samples_ms': samples,
                            'median_ms': statistics.median(samples), 'max_ms': max(samples)}
            print(binary.name, name, round(statistics.median(samples), 2), flush=True)
            output.write_text(json.dumps(result, indent=2) + '\n')
    finally:
        server.stop()
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ['baseline-root', 'baseline', 'candidate', 'directory', 'output']:
        parser.add_argument('--' + arg, type=Path, required=True)
    args = parser.parse_args()
    args.directory.mkdir(parents=True, exist_ok=True)
    args.output.mkdir(parents=True, exist_ok=True)
    fixture = args.directory / 'fixture'
    if not fixture.exists():
        prepare(args.baseline, fixture)
        with sqlite3.connect(fixture / 'tunetrail.db') as conn:
            # One profile holds the full million, and exactly half precede the UTC cutoff.
            conn.execute('UPDATE listens SET profile_id=1')
            conn.execute('UPDATE listens SET listened_at=(export_sequence-1)*63 WHERE export_sequence<=500000')
            conn.commit()
            counts = conn.execute('SELECT count(*),sum(listened_at<31536000) FROM listens WHERE profile_id=1').fetchone()
            assert counts == (1000000, 500000), counts
            plans = {}
            for name, query, params in [
                ('first_date', 'SELECT listened_at FROM listens WHERE profile_id=? AND listened_at>=? ORDER BY listened_at LIMIT 1', (1,31536000)),
                ('cold_health', 'SELECT COUNT(*) FROM listens WHERE profile_id=? AND listened_at<? AND listened_at<=?', (1,31536000,31535999)),
                ('calendar', 'SELECT DISTINCT listened_at FROM listens WHERE profile_id=? AND listened_at BETWEEN ? AND ?', (1,31536000,2000000000))]:
                plans[name] = [row[3] for row in conn.execute('EXPLAIN QUERY PLAN '+query,params)]
            (args.output / 'fixture.json').write_text(json.dumps({'listens':counts[0], 'undated':counts[1], 'plans':plans},indent=2)+'\n')
    # A failed preparation must not silently reuse a partial history on the next run.
    with sqlite3.connect(f'file:{fixture / "tunetrail.db"}?mode=ro', uri=True) as conn:
        counts = conn.execute('SELECT count(*),sum(listened_at<31536000) FROM listens WHERE profile_id=1').fetchone()
        assert counts == (1000000, 500000), counts
    candidate_root = Path(__file__).resolve().parents[1]
    # Alternating order reduces systematic thermal/cache bias.
    for index, label in enumerate(['main', 'candidate', 'candidate', 'main']):
        baseline = label == 'main'
        run(args.baseline if baseline else args.candidate,
            args.baseline_root if baseline else candidate_root,
            fixture, args.directory / f'final-{index}-{label}', args.output / f'{index}-{label}.json')


if __name__ == '__main__':
    main()
