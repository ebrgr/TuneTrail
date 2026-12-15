#!/usr/bin/env python3
"""Validate Go pages using a real API process and a disposable current-schema SQLite database.

--serve keeps the process for screenshots until Ctrl+C. Never loads the project's .env.
"""
import argparse
import json
from pathlib import Path
import admin_actions as actions
import re
import signal
import sqlite3
import time
import urllib.parse
import uuid
from validate_multiuser import LATEST_SCHEMA_VERSION, Server, WEB, LBZ, ROOT


def upload_image(server, path, data):
    from validate_admin_webui import Forms, multipart
    kind, item_id = path.split('/')[-3:-1]
    base = f'/mara/manage/{kind}/{item_id}'
    f = Forms(server)
    profile = actions.profile(server, 'mara')
    fields = dict(csrf_token=f.token(base+'/image'), submission_token=f.ticket(),
                  profile_id=profile['id'], profile_slug='mara')
    body, content_type = multipart(fields, data, field='image', name='fixture.webp')
    f.request('POST', base+'/artwork', body, expected=303, headers={'Content-Type':content_type})


def catalog_ids(server, slug, kind):
    """Discover scoped local IDs from the browser ranking links."""
    group = {'artist':'artists', 'album':'albums', 'track':'tracks'}[kind]
    page = server.request('GET', f'/{slug}/chart/top/{group}?period=all_time&limit=500')
    ids = {int(value) for value in re.findall(f'href="/{slug}/{kind}/([1-9][0-9]*)'.encode(), page)}
    assert ids, f'No {kind} fixture records for {slug}'
    return sorted(ids)


def seed(server):
    server.login()
    profile = server.request('GET', WEB + '/profiles')[0]
    actions.save_profile(server, profile["slug"], {"display_name":"Mara Silva", "slug":"mara"})
    for name, slug in [('Luna Paz', 'luna'), ('Iara Costa', 'iara')]:
        actions.create_profile(server, {'display_name':name,'slug':slug,'icon':'music'})
    key = actions.keys(server, 'mara')[0]['key']
    now = int(time.time()) // 60 * 60 - 3600
    artists = ['Estação Azul', 'Maré Baixa', 'Órbita', '花と光', 'Entre Rios']
    titles = ['Primeira Luz', 'Mar Aberto', 'Dança Lenta', 'Um Lugar', 'Ao Longe', 'Brisa', 'Horizonte', 'Noite Clara', 'Caminhos', 'Chuva', 'Satélite', '花と光']
    payload = []
    for i in range(152):
        age = i * 1800 if i < 140 else (40 + i - 140) * 86400
        payload.append({'listened_at': now - age, 'track_metadata': {'artist_name': artists[i % 5], 'release_name': ['Horizonte', 'Depois da Chuva', 'Satélite', '夜の色', 'Caminhos'][i % 5], 'track_name': titles[i % 12], 'additional_info': {'duration': 180}}})
    server.request('POST', LBZ + '/submit-listens', {'listen_type': 'import', 'payload': payload}, token=key)
    second = actions.keys(server, 'luna')[0]['key']
    server.request('POST', LBZ + '/submit-listens', {'listen_type': 'single', 'payload': [{'listened_at': now, 'track_metadata': {'artist_name': 'Luna Artist', 'release_name': 'Luna Album', 'track_name': 'Exclusive Luna Song'}}]}, token=second)
    server.wait_listens(WEB + '/profiles/mara', 152)
    server.wait_listens(WEB + '/profiles/luna', 1)
    # Local generated artwork, uploaded through the real administrative endpoint.
    image = (ROOT / 'assets/preview/avatar.webp').read_bytes()
    for kind in ['artists', 'albums']:
        records = catalog_ids(server, 'mara', kind[:-1])
        for record in records[:5]:
            upload_image(server, WEB + f'/{kind[:-1]}/{record}/image', image)
    return key


def validate(server, key):
    """Verify public rendering, including server-side media action visibility."""
    pages = ['/', '/mara?period=all_time', '/mara/milestones?tz=UTC', '/mara/chart/top/artists', '/mara/chart/top/albums', '/mara/chart/top/tracks', '/mara/listens?limit=100&page=2', '/iara']
    for path in pages:
        content = server.request('GET', path).decode()
        assert 'data-assets="/web-assets"' in content, f'Go HTML not served: {path}'
        assert key not in content and 'Exclusive Luna Song' not in content
    stats = server.request('GET', WEB + '/profiles/mara/stats?period=all_time')
    home = server.request('GET', '/mara?period=all_time').decode()
    assert f'data-listen-count="{stats["listen_count"]}"' in home
    assert stats['listen_count'] == 152
    # Permanent milestones are earned lazily and use the historical crossing event date.
    milestones = server.request('GET', '/mara/milestones?tz=UTC').decode()
    assert 'data-earned="plays.100"' in milestones and '<time datetime=' in milestones
    assert len(re.findall(r'data-milestone="', milestones)) == 35
    assert 'data-earned=' not in server.request('GET', '/iara/milestones?tz=UTC').decode()
    with sqlite3.connect(server.directory / 'tunetrail.db') as conn:
        profile_id = conn.execute("SELECT id FROM listening_profiles WHERE slug='mara'").fetchone()[0]
        crossed_at = conn.execute('SELECT listened_at FROM listens WHERE profile_id=? ORDER BY listened_at,export_sequence LIMIT 1 OFFSET 99', (profile_id,)).fetchone()[0]
        earned_at = conn.execute("SELECT earned_at FROM profile_achievements WHERE profile_id=? AND achievement_id='plays.100'", (profile_id,)).fetchone()[0]
        assert earned_at == crossed_at

    first = server.request('GET', LBZ + '/user/mara/listens?count=100')['payload']['listens']
    assert len(first) == 100
    result = server.request('GET', LBZ + f'/user/mara/listens?count=100&max_ts={first[-1]["listened_at"]}')['payload']['listens']
    history = server.request('GET', '/mara/listens?limit=100&page=2').decode()
    assert len(re.findall(r'<tr data-track-id=', history)) == len(result) == 52
    for params in ['limit=-1', 'page=-1', 'month=13', 'year=2025&week=53', 'period=unknown', 'page=99999999999999']:
        server.request('GET', '/mara/listens?' + params, expected=400)
    server.request('GET', '/missing', expected=404)
    # Resolution order can differ across profiles, so use IDs visible to Mara.
    entity_ids = {kind: catalog_ids(server, 'mara', kind)[0] for kind in ('artist', 'album', 'track')}
    for kind, entity_id in entity_ids.items():
        content = server.request('GET', f'/mara/{kind}/{entity_id}').decode()
        assert 'data-assets="/web-assets"' in content
        assert 'data-media-task' not in content
        admin_content = server.request('GET', f'/mara/{kind}/{entity_id}', admin=True).decode()
        assert f'/mara/manage/{kind}/{entity_id}/edit' in admin_content
        assert 'data-media-task' in admin_content
        server.request('GET', f'/mara/{kind}/0', expected=400)
        server.request('GET', f'/iara/{kind}/{entity_id}', expected=404)
        assert 'data-admin-ui="go"' in server.request('GET', f'/mara/manage/{kind}/{entity_id}', admin=True).decode()
    assert 'data-assets="/web-assets"' in server.request('GET', '/mara/rewind?year=2026&month=1').decode()
    server.request('GET', '/admin')
    assert 'Exclusive Luna Song' not in server.request('GET', '/mara/search?q=Exclusive').decode()
    assert 'Exclusive Luna Song' in server.request('GET', '/luna/search?q=Exclusive').decode()
    assert server.request('GET', WEB + '/config')['web_ui'] == 'go'
    # Graph totals and profile scope are rendered by the page; bucket validation
    # and contiguous intervals are covered by the SQLite and webui Go tests.
    interest_totals = {}
    for kind, entity_id in entity_ids.items():
        page = server.request('GET', f'/mara/{kind}/{entity_id}').decode()
        total = int(re.search(r'data-listen-count="(\d+)"', page)[1])
        assert f'{total} plays in 16 intervals' in page or f'{total} play in 16 intervals' in page
        interest_totals[kind] = total
        server.request('GET', f'/luna/{kind}/{entity_id}', expected=404)
    # Auth and origin checks use a disposable record, then restore it for comparisons.
    # The key-scoped extension retains local IDs needed to address an HTML editing task.
    listen = server.request('GET', '/apis/tunetrail/v1/listens?limit=1', token=key)['items'][0]
    from datetime import datetime
    timestamp = int(datetime.fromisoformat(listen['time'].replace('Z', '+00:00')).timestamp())
    track_id = listen['track']['id']
    target = f'/mara/manage/track/{track_id}/listen-delete'
    server.request('POST', target, token=key, expected=401)
    values = dict(unix=str(timestamp), confirm='1')
    actions.media(server, 'mara', 'track', track_id, 'listen-delete', values,
                  expected=403, headers={'Origin':'https://elsewhere.invalid'})
    actions.media(server, 'mara', 'track', track_id, 'listen-delete', values)
    actions.media(server, 'mara', 'track', track_id, 'listen-add',
                  dict(local_time=datetime.fromtimestamp(timestamp, __import__('datetime').timezone.utc).strftime('%Y-%m-%dT%H:%M'),timezone='UTC'))
    # The application database is tunetrail.db since ISSUE-046; koito.db is only the legacy source.
    with sqlite3.connect(server.directory / 'tunetrail.db') as conn:
        assert conn.execute("SELECT earned_at FROM profile_achievements WHERE profile_id=? AND achievement_id='plays.100'", (profile_id,)).fetchone()[0] == earned_at
        assert conn.execute('PRAGMA integrity_check').fetchone()[0] == 'ok'
        assert not conn.execute('PRAGMA foreign_key_check').fetchall()
        assert conn.execute('SELECT MAX(version_id) FROM goose_db_version WHERE is_applied=1').fetchone()[0] == LATEST_SCHEMA_VERSION
    return {'profiles': 3, 'mara_listens': stats['listen_count'], 'history_page_2': 52, 'schema': LATEST_SCHEMA_VERSION, 'interest_totals': interest_totals, 'http_pages': pages, 'checks': ['persistent milestone dates and scoped collection', 'scoping', 'API/HTML parity', 'invalid filters', 'interest intervals and bounds', 'Go management links and media', 'admin authentication', 'same-origin mutations', 'SQLite integrity']}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--work-dir', type=Path, required=True, help='Must be a new directory')
    parser.add_argument('--serve', action='store_true')
    parser.add_argument('--go-port', type=int)
    args = parser.parse_args()
    root = args.work_dir.resolve(); root.mkdir(parents=True, exist_ok=False); root.chmod(0o700)
    binary = args.binary.resolve()
    go = Server(binary, root / 'go', environment={'KOITO_WEB_UI': 'go', 'TUNETRAIL_FORCE_TZ': 'America/Sao_Paulo'}, port=args.go_port)
    try:
        # The React comparison server was removed with React itself (ISSUE-030).
        go.start(); key = seed(go); report = validate(go, key)
        report.update(go_url=go.origin)
        (root / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
        print(json.dumps(report), flush=True)
        if args.serve:
            signal.signal(signal.SIGTERM, lambda *_: (_ for _ in ()).throw(KeyboardInterrupt()))
            while True: time.sleep(1)
    except KeyboardInterrupt:
        pass
    finally:
        go.stop()

if __name__ == '__main__': main()
