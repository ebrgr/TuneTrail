#!/usr/bin/env python3
"""Validate profile isolation against real servers and disposable fixtures."""
import argparse
import contextlib
import json
import queue
import re
import shutil
import sqlite3
import tempfile
import threading
import time
import urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import admin_actions as actions

from roadmap05_fixture import BASE, disposable_fixture
from validate_multiuser import LBZ, WEB, Server
from validate_admin_webui import Forms


@contextlib.contextmanager
def relay_receiver():
    """Capture fictional relay requests in one local process."""
    messages=queue.Queue()
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path != '/validate-token':
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.end_headers()
            self.wfile.write(b'{"valid":true,"user_name":"fixture"}')

        def do_POST(self):
            content=self.rfile.read(int(self.headers.get('Content-Length','0')))
            messages.put((self.headers.get('Authorization'),json.loads(content)))
            self.send_response(200);self.end_headers()
        def log_message(self,*_): pass
    server=ThreadingHTTPServer(('127.0.0.1',0),Handler)
    thread=threading.Thread(target=server.serve_forever,daemon=True);thread.start()
    try: yield f'http://127.0.0.1:{server.server_port}',messages
    finally: server.shutdown();server.server_close();thread.join()


def seed_server(binary,root,mode,large=False):
    """Copy a fixture into a fresh directory before starting the application."""
    directory=root/(mode+('-large' if large else ''))
    directory.mkdir()
    with disposable_fixture(large) as source:
        shutil.copyfile(source,directory/'tunetrail.db')
    return Server(binary,directory,environment={'KOITO_WEB_UI':mode,'TUNETRAIL_FORCE_TZ':'UTC'})


def scrobble(track,stamp,kind='single'):
    """Build a fictional ListenBrainz payload with a conflicting claimed profile."""
    return {'listen_type':kind,'profile_id':2,'payload':[{'listened_at':stamp,
      'track_metadata':{'artist_name':'Artista comum','release_name':'Álbum comum',
                        'track_name':track,'additional_info':{'duration':180}}}]}


def checked_json(server,slug,suffix):
    """Read a JSON endpoint using only the explicit profile URL."""
    return server.request('GET',WEB+'/profiles/'+slug+suffix)


def run_fixture(binary,root,mode):
    """Check independent per-profile read oracles before and after mutations."""
    server=seed_server(binary,root,mode)
    try:
        server.start();server.login()
        rankings={
          'alpha':{'artists':{'Artista comum':3,'Artista Beta':2},'releases':{('Álbum comum','Artista comum, Artista Beta'):2,('Álbum comum','Artista comum'):1},'recordings':{'Faixa comum':2,'Outra Alpha':1}},
          'beta':{'artists':{'Artista comum':1,'Artista Beta':2},'releases':{('Álbum comum','Artista comum, Artista Beta'):1,('Álbum Beta','Artista Beta'):1},'recordings':{'Faixa comum':1,'Só Beta':1}},
          'empty':{'artists':{},'releases':{},'recordings':{}},
        }
        for slug,count in [('alpha',3),('beta',2),('empty',0)]:
            assert checked_json(server,slug,'/stats?period=all_time')['listen_count']==count
            history=server.request('GET',LBZ+f'/user/{slug}/listens')['payload']
            assert len(history['listens'])==count
            assert server.request('GET',LBZ+f'/user/{slug}/listen-count')['payload']['count']==count
            assert checked_json(server,slug,'/summary?period=all_time')['plays']==count
            for kind, name in [('artists','artist_name'),('releases','release_name'),('recordings','track_name')]:
                result=server.request('GET',LBZ+f'/stats/user/{slug}/{kind}?range=all_time',expected=200 if count else 204)
                if count:
                    items = result['payload'][kind]
                    actual = {(x[name],x['artist_name']) if kind=='releases' else x[name]:x['listen_count'] for x in items}
                    assert len(items) == len(rankings[slug][kind])
                    assert actual == rankings[slug][kind], (slug,kind,result)
            result=server.request('GET',LBZ+f'/stats/user/{slug}/listening-activity?range=all_time',expected=200 if count else 204)
            if count:
                assert sum(x['listen_count'] for x in result['payload']['listening_activity'])==count
        # Preserve the original local catalog totals alongside upstream tuple rankings.
        for slug, groups in {'alpha':{'artist':{1:3,2:2},'album':{1:3},'track':{1:2,4:1}},
                             'beta':{'artist':{1:1,2:2},'album':{1:1,2:1},'track':{1:1,2:1}}}.items():
            for kind, items in groups.items():
                for item_id, expected in items.items():
                    assert checked_json(server,slug,f'/{kind}/{item_id}')['listen_count']==expected
        # Cookies and a player key for Beta do not override Alpha's URL scope.
        mixed=server.request('GET',WEB+'/profiles/alpha/stats?period=all_time',admin=True,token='fixture-beta-key')
        assert mixed['listen_count']==3
        assert sum(x['track_metadata']['track_name']=='Só Beta' for x in server.request('GET',LBZ+'/user/alpha/listens')['payload']['listens'])==0
        assert sum(x['track_metadata']['track_name']=='Só Beta' for x in server.request('GET',LBZ+'/user/beta/listens')['payload']['listens'])==1
        # IDs 2/3 have no Alpha listens; unplayed catalog is never public search.
        for kind,id_ in [('track',2),('track',3),('album',2),('album',3),('artist',3)]:
            server.request('GET',WEB+f'/profiles/alpha/{kind}/{id_}',expected=404)
        assert not checked_json(server,'alpha','/search?q=S%C3%B3%20Beta')['tracks']
        assert len(checked_json(server,'beta','/search?q=S%C3%B3%20Beta')['tracks'])==1
        assert not checked_json(server,'alpha','/search?q=id%3A2')['tracks']
        assert not checked_json(server,'empty','/search?q=Faixa')['tracks']
        for slug,expected in [('alpha',2),('beta',1)]:
            track=checked_json(server,slug,'/track/1');assert track['listen_count']==expected
            aliases=checked_json(server,slug,'/track/1/aliases');assert aliases
            interest=checked_json(server,slug,'/track/1/interest?buckets=4')
            assert sum(x['listen_count'] for x in interest)==expected
            for suffix in ('/track/1/artists','/album/1/artists','/album/1/aliases','/artist/1/aliases'):
                assert checked_json(server,slug,suffix)
        for path in ['/track/2/artists','/track/2/aliases','/album/2/artists','/album/2/aliases','/artist/3/aliases']:
            server.request('GET',WEB+'/profiles/alpha'+path,expected=404)
        if mode=='go':
            for slug,count in [('alpha',3),('beta',2),('empty',0)]:
                home=server.request('GET',f'/{slug}?period=all_time')
                assert f'data-listen-count="{count}"'.encode() in home
            for path in ['/alpha?period=all_time','/alpha/chart/top/tracks','/alpha/listens','/alpha/track/1','/empty']:
                page=server.request('GET',path);assert b'S\xc3\xb3 Beta' not in page
            assert b'S\xc3\xb3 Beta' in server.request('GET','/beta/listens')
            server.request('GET','/alpha/track/1?track_id=2',expected=400)
            assert b'/alpha/track/2' not in server.request('GET','/alpha/search?q=S%C3%B3%20Beta')
            assert b'/beta/track/2' in server.request('GET','/beta/search?q=S%C3%B3%20Beta')
            management='/alpha/manage/track/1?merge_query=S%C3%B3%20Beta'
            assert b'Review merge into' not in server.request('GET',management)
            assert b'Review merge into S\xc3\xb3 Beta' in server.request('GET',management,admin=True)
        for slug,count in [('alpha',3),('beta',2),('empty',0)]:
            export=server.request('GET',WEB+f'/profiles/{slug}/export',admin=True)
            assert len(export['listens'])==count
        server.request('GET',"/apis/tunetrail/v1/stats",expected=409)
        # Same profile/track/timestamp is ignored; a claimed profile ID cannot reassign the key.
        server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',BASE),token='fixture-alpha-key')
        assert checked_json(server,'alpha','/stats')['listen_count']==3
        assert checked_json(server,'beta','/stats')['listen_count']==2
        server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',BASE+10),token='fixture-alpha-key',admin=True)
        server.wait_listens(WEB + '/profiles/alpha', 4)
        assert checked_json(server,'beta','/stats')['listen_count']==2
        server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',0,'playing_now'),token='fixture-beta-key')
        assert server.request('GET',LBZ+'/user/beta/playing-now')['payload']['count']
        assert not server.request('GET',LBZ+'/user/alpha/playing-now')['payload']['count']
        stale=None
        if mode=='go':
            forms=Forms(server);page=forms.request('GET','/account')[0]
            csrf=re.search(rb'name="csrf_token" value="([^"]+)"',page)[1].decode()
            ticket=re.search(rb'name="submission_token" value="([^"]+)"',page)[1].decode()
            stale=urllib.parse.urlencode({'csrf_token':csrf,'submission_token':ticket,'profile_slug':'alpha','display_name':'Wrong','slug':'alpha'}).encode()
        actions.save_profile(server,'alpha',{'display_name':'Alpha Renamed','slug':'alpha-new'})
        if stale is not None:
            forms.request('POST','/admin/profile/1/save',stale,expected=409,headers={'Content-Type':'application/x-www-form-urlencoded'})
            assert checked_json(server,'alpha-new','')['display_name']=='Alpha Renamed'
        server.request('GET',WEB+'/profiles/alpha/stats',expected=404)
        assert checked_json(server,'alpha-new','/stats')['listen_count']==4
        assert server.request('GET',LBZ+'/validate-token',token='fixture-alpha-key')['user_name']=='alpha-new'
        with sqlite3.connect(server.directory/'tunetrail.db') as db:
            assert db.execute('PRAGMA integrity_check').fetchall()==[('ok',)]
            assert db.execute('PRAGMA foreign_key_check').fetchall()==[]
            assert db.execute('SELECT profile_id,count(*) FROM listens GROUP BY profile_id ORDER BY profile_id').fetchall()==[(1,4),(2,2)]
        server.stop();server.start()
        assert checked_json(server,'alpha-new','/stats')['listen_count']==4
        assert not server.request('GET',LBZ+'/user/beta/playing-now')['payload']['count']
        return {'mode':mode,'profile_counts':{'alpha':4,'beta':2,'empty':0},'integrity':'ok','restart':'ok'}
    finally: server.stop()


def run_large_export(binary,root):
    """Verify the literal export count and uniqueness at a tied page boundary."""
    server=seed_server(binary,root,'go',large=True)
    try:
        server.start();server.login()
        doc=server.request('GET',WEB+'/profiles/alpha/export',admin=True)
        assert len(doc['listens'])==1005
        keys=[(x['listened_at'],x['track']['aliases'][0]['alias']) for x in doc['listens']]
        assert len(set(keys))==1005
        assert len(server.request('GET',WEB+'/profiles/beta/export',admin=True)['listens'])==2
        return {'export_alpha':len(keys),'export_unique':len(set(keys)),'export_beta':2}
    finally:server.stop()


def run_import_relay_and_cache(binary,root):
    """Use separate servers for destructive import, relay and cache scenarios."""
    (root/'separate').mkdir()
    server=seed_server(binary,root/'separate','go')
    try:
        server.start();server.login()
        # Forms opened in two tabs retain their own profile, token and destination.
        forms=Forms(server)
        pages=[forms.request('GET','/account' if i==1 else f'/admin?profile={i}')[0] for i in (1,2)]
        tokens=[]
        for page in pages:
            csrf=re.search(rb'name="csrf_token" value="([^"]+)"',page)[1].decode()
            ticket=re.search(rb'name="submission_token" value="([^"]+)"',page)[1].decode()
            tokens.append((csrf,ticket))
        assert tokens[0][1]!=tokens[1][1]
        for i,slug,name in [(1,'alpha','Alpha Tab'),(2,'beta','Beta Tab')]:
            csrf,ticket=tokens[i-1]
            body=urllib.parse.urlencode({'csrf_token':csrf,'submission_token':ticket,'profile_slug':slug,'display_name':name,'slug':slug}).encode()
            forms.request('POST',f'/admin/profile/{i}/save',body,expected=303,headers={'Content-Type':'application/x-www-form-urlencoded'})
        assert checked_json(server,'alpha','')['display_name']=='Alpha Tab'
        assert checked_json(server,'beta','')['display_name']=='Beta Tab'
        exported=server.request('GET',WEB+'/profiles/alpha/export',admin=True)
        server.upload('empty','koito',json.dumps(exported).encode())
        assert checked_json(server,'empty','/stats')['listen_count']==3
        assert checked_json(server,'alpha','/stats')['listen_count']==3
        assert checked_json(server,'beta','/stats')['listen_count']==2
        with relay_receiver() as (url_a,msg_a), relay_receiver() as (url_b,msg_b):
            for slug, url in [('alpha', url_a), ('beta', url_b)]:
                permissions = WEB + '/profiles/' + slug + '/relay/permissions'
                host = urllib.parse.urlsplit(url).netloc
                server.request('PUT', permissions, {'host_port': host, 'allow_http': True}, admin=True, expected=204)
                server.request('PUT', permissions, {'host_port': host, 'cidr': '127.0.0.1/32', 'allow_private': True}, admin=True, expected=204)
            server.request('PUT',WEB+'/profiles/alpha/relay',{'url':url_a,'token':'fictional-relay-alpha'},admin=True,expected=204)
            server.request('PUT',WEB+'/profiles/beta/relay',{'url':url_b,'token':'fictional-relay-beta'},admin=True,expected=204)
            server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',BASE+20),token='fixture-alpha-key')
            server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',BASE+21),token='fixture-beta-key')
            header_a,payload_a=msg_a.get(timeout=5);header_b,payload_b=msg_b.get(timeout=5)
            assert header_a=='Token fictional-relay-alpha' and header_b=='Token fictional-relay-beta'
            assert payload_a['payload'][0]['listened_at']==BASE+20
            assert payload_b['payload'][0]['listened_at']==BASE+21
            assert msg_a.empty() and msg_b.empty()
            server.request('DELETE',WEB+'/profiles/alpha/relay',admin=True,expected=204)
            server.request('DELETE',WEB+'/profiles/beta/relay',admin=True,expected=204)
        # Personal deletion uses the administration review. A stale global cache is tested below with a disposable fixture deletion.
        server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',0,'playing_now'),token='fixture-beta-key')
        server.request('POST',LBZ+'/submit-listens',scrobble('Outra Alpha',0,'playing_now'),token='fixture-alpha-key')
        assert server.request('GET',LBZ+'/user/alpha/playing-now')['payload']['listens'][0]['track_metadata']['track_name']=='Outra Alpha'
        assert server.request('GET',LBZ+'/user/beta/playing-now')['payload']['listens'][0]['track_metadata']['track_name']=='Faixa comum'
        before_personal=checked_json(server,'alpha','/stats')['listen_count']
        actions.catalog_confirm(server,'alpha','track',4,'delete')
        assert checked_json(server,'alpha','/stats')['listen_count'] < before_personal
        assert server.request('GET',LBZ+'/user/beta/playing-now')['payload']['listens'][0]['track_metadata']['track_name']=='Faixa comum'
        # The removed global DELETE had no HTML equivalent: model a stale cache with fixture SQL,
        # retaining the original lazy invalidation assertion as well as the HTML personal-delete check.
        with sqlite3.connect(server.directory/'tunetrail.db') as db:
            db.execute('PRAGMA foreign_keys=ON')
            # The fixture has no submitted artist-name payloads; SQLite still resolves this generated-column function during cascading deletion.
            db.create_function('tt_received_artist_names',1,lambda _: '[]',deterministic=True)
            db.execute('DELETE FROM tracks WHERE id=4')
        assert not server.request('GET',LBZ+'/user/alpha/playing-now')['payload']['count']
        assert server.request('GET',LBZ+'/user/beta/playing-now')['payload']['listens'][0]['track_metadata']['track_name']=='Faixa comum'
        # Revocation affects the player's own profile without invalidating the other key.
        actions.revoke_key(server,'alpha',1)
        assert server.request('GET',LBZ+'/validate-token',token='fixture-alpha-key')['valid'] is False
        assert server.request('GET',LBZ+'/validate-token',token='fixture-beta-key')['valid']
        with sqlite3.connect(server.directory/'tunetrail.db') as db:
            assert db.execute('PRAGMA integrity_check').fetchall()==[('ok',)]
            assert db.execute('PRAGMA foreign_key_check').fetchall()==[]
        return {'two_tabs':'ok','import_to_empty':3,'isolated_relays':2,'cache_delete':'ok','key_revocation':'ok'}
    finally: server.stop()


def run_legacy_and_merge(binary,root):
    """Exercise profile lifecycle, legacy routing and cache after merge."""
    (root/'legacy').mkdir()
    server=seed_server(binary,root/'legacy','go')
    try:
        server.start();server.login()
        # A reviewed administration merge invalidates affected now-playing entries and preserves both occurrences.
        server.request('POST',LBZ+'/submit-listens',scrobble('Outra Alpha',0,'playing_now'),token='fixture-alpha-key')
        server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',0,'playing_now'),token='fixture-beta-key')
        actions.catalog_confirm(server,'alpha','track',4,'merge',to=1)
        assert server.request('GET',LBZ+'/user/alpha/playing-now')['payload']['count'] == 0
        assert server.request('GET',LBZ+'/user/beta/playing-now')['payload']['count'] == 0
        with sqlite3.connect(server.directory/'tunetrail.db') as db:
            rows=db.execute('SELECT id,recording_id FROM occurrences WHERE id IN (1,4) ORDER BY id').fetchall()
            assert len(rows)==2 and rows[0][1]==rows[1][1]
            assert db.execute('SELECT profile_id,count(*) FROM listens GROUP BY profile_id ORDER BY profile_id').fetchall()==[(1,3),(2,2)]
        server.request('POST',LBZ+'/submit-listens',scrobble('Faixa comum',0,'playing_now'),token='fixture-alpha-key')
        forms=Forms(server);page=forms.request('GET','/admin?profile=2')[0]
        csrf=re.search(rb'name="csrf_token" value="([^"]+)"',page)[1].decode()
        ticket=re.search(rb'name="submission_token" value="([^"]+)"',page)[1].decode()
        stale=urllib.parse.urlencode({'csrf_token':csrf,'submission_token':ticket,'profile_slug':'beta','display_name':'Wrong','slug':'beta'}).encode()
        profiles=server.request('GET',WEB+'/profiles')
        server.request('GET',"/apis/tunetrail/v1/stats",expected=409)
        for profile in profiles:
            slug=profile['slug']
            if slug=='alpha':continue
            count=checked_json(server,slug,'/stats')['listen_count']
            actions.delete_profile(server,slug,{'display_name':profile['display_name'],'listen_count':count})
        server.request('GET',WEB+'/profiles/beta/stats',expected=404)
        forms.request('POST','/admin/profile/2/save',stale,expected=404,headers={'Content-Type':'application/x-www-form-urlencoded'})
        assert server.request('GET',LBZ+'/validate-token',token='fixture-beta-key')['valid'] is False
        assert server.request('GET',LBZ+'/user/alpha/playing-now')['payload']['count']
        assert server.request('GET',"/apis/tunetrail/v1/stats")['listen_count']==3
        actions.create_profile(server,{'display_name':'Reserved','slug':'admin'},expected=400)
        actions.delete_profile(server,'alpha',{'display_name':'Alpha','listen_count':3},expected=409)
        assert server.request('GET',"/apis/tunetrail/v1/stats")['listen_count']==3
        assert len(server.request('GET',WEB+'/profiles'))==1
        with sqlite3.connect(server.directory/'tunetrail.db') as db:
            assert db.execute('PRAGMA integrity_check').fetchall()==[('ok',)]
            assert db.execute('PRAGMA foreign_key_check').fetchall()==[]
        return {'legacy_profile_counts':'many/one/zero','merge_cache':'ok','profile_deletion':'ok','reserved_slug':'rejected'}
    finally: server.stop()


def main():
    """Run both modes in fresh directories and remove all test data."""
    parser=argparse.ArgumentParser();parser.add_argument('--binary',type=Path,required=True);args=parser.parse_args()
    with tempfile.TemporaryDirectory(prefix='koito-isolation-019-') as work:
        root=Path(work);report=[run_fixture(args.binary.resolve(),root,mode) for mode in ('go',)]
        report.append(run_large_export(args.binary.resolve(),root))
        report.append(run_import_relay_and_cache(args.binary.resolve(),root))
        report.append(run_legacy_and_merge(args.binary.resolve(),root))
    print(json.dumps(report,indent=2))


if __name__=='__main__':main()
