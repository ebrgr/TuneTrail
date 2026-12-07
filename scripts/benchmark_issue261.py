#!/usr/bin/env python3
"""Compare v0.0.150 and ISSUE-261 on disposable, identical synthetic histories."""
import argparse
import concurrent.futures
import json
import hashlib
import math
import platform
import shutil
import sqlite3
import subprocess
import time
from pathlib import Path
from benchmark_issue177 import prepare
from validate_multiuser import Server, WEB, scrobble


def percentiles(values):
    """Nearest-rank percentiles retain their raw samples for review."""
    ordered = sorted(values)
    return {f'p{p}_ms': ordered[math.ceil(len(ordered)*p/100)-1] for p in (50,95,99)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ('directory','baseline-root','output'):
        parser.add_argument('--'+arg,type=Path,required=True)
    parser.add_argument('--samples',type=int,default=20)
    parser.add_argument('--prepare-only',action='store_true')
    parser.add_argument('--rounds',default='0,1',help='round indexes: 0=base,1=candidate,2=candidate,3=base')
    args=parser.parse_args()
    args.directory.mkdir(parents=True,exist_ok=True)
    args.output.mkdir(parents=True,exist_ok=True)
    fixture=args.directory/'fixture'
    if not fixture.exists():
        prepare(args.directory/'baseline',fixture)
        with sqlite3.connect(fixture/'tunetrail.db') as c:
            c.execute('UPDATE listens SET profile_id=1')
            c.execute('UPDATE listens SET listened_at=(export_sequence-1)*63 WHERE export_sequence<=500000')
            c.commit()
            assert c.execute('SELECT count(*),sum(listened_at<31536000) FROM listens').fetchone()==(1000000,500000)
    # Use 19,998 heard recordings and 3,334 release/artist identities, with genuine June discoveries.
    marker=fixture/'high-cardinality-261.json'
    if not marker.exists():
        from roadmap05_fixture import register_functions
        with register_functions(sqlite3.connect(fixture/'tunetrail.db')) as c:
            for i in range(10000,13334):
                c.execute('INSERT INTO artists(id) VALUES(?)',(i,))
                c.execute("INSERT INTO artist_aliases VALUES(?,?,'fixture',1)",(i,f'High artist {i}'))
                c.execute('INSERT INTO releases(id) VALUES(?)',(i,))
                c.execute("INSERT INTO release_aliases VALUES(?,?,'fixture',1)",(i,f'High release {i}'))
                c.execute('INSERT INTO artist_releases VALUES(?,?,1)',(i,i))
            for i in range(10000,30000):
                parent=10000+(i-10000)//6
                c.execute('INSERT INTO tracks(id,release_id,duration) VALUES(?,?,180)',(i,parent))
                c.execute("INSERT INTO track_aliases VALUES(?,?,'fixture',1)",(i,f'High track {i}'))
                c.execute('INSERT INTO artist_tracks VALUES(?,?,1)',(parent,i))
            c.execute('UPDATE listens SET track_id=10000+((export_sequence*7919)%19800)')
            # Reserve the final 198 recordings (33 releases/artists) for the measured month/year.
            rows=c.execute('SELECT export_sequence FROM listens WHERE listened_at BETWEEN 1685577600 AND 1688169599 ORDER BY export_sequence LIMIT 1000').fetchall()
            assert len(rows)==1000
            c.executemany('UPDATE listens SET track_id=? WHERE export_sequence=?',((29800+i%198,seq) for i,(seq,) in enumerate(rows)))
            c.commit()
            c.execute('PRAGMA wal_checkpoint(TRUNCATE)')
            assert c.execute('SELECT count(*),sum(listened_at<31536000) FROM listens').fetchone()==(1000000,500000)
            counts=c.execute('SELECT count(DISTINCT track_id) FROM listens').fetchone()[0]
            assert counts==19998,counts
            marker.write_text(json.dumps({'heard_recordings':counts,'reserved_discoveries':198})+'\n')
    root=Path(__file__).resolve().parents[1]
    metadata={'machine':platform.platform(),'samples_per_round':args.samples,'baseline':'v0.0.150',
              'fixture':'seed 133; 1,000,000 profile-1 events; 50% undated; 19,998 heard recordings; 3,333 heard release/artist identities; 198 reserved June discoveries; profiles 2/3 empty',
              'method':'selected paired rounds; first request per route (not OS cold); nearest-rank percentiles'}
    metadata['binary_sha256']={name:hashlib.sha256((args.directory/name).read_bytes()).hexdigest() for name in ('baseline','candidate')}
    metadata['machine_details']=subprocess.check_output(['sysctl','-n','hw.model','machdep.cpu.brand_string','hw.memsize','hw.logicalcpu'],text=True).splitlines() if platform.system()=='Darwin' else [platform.machine()]
    (args.output/'environment.json').write_text(json.dumps(metadata,indent=2)+'\n')
    if args.prepare_only:
        return
    selected={int(i) for i in args.rounds.split(',')}
    for index,label in enumerate(('baseline','candidate','candidate','baseline')):
        if index not in selected:
            continue
        directory=args.directory/f'round-{index}-{label}'
        directory.mkdir(exist_ok=True)
        # A resumed round must not replay stale SQLite sidecars from an interrupted server.
        for suffix in ('-wal','-shm'):
            (directory/('tunetrail.db'+suffix)).unlink(missing_ok=True)
        shutil.copyfile(fixture/'tunetrail.db',directory/'tunetrail.db')
        revision_root=args.baseline_root if label=='baseline' else root
        server=Server(args.directory/label,directory,environment={
            'TUNETRAIL_WEB_DIR':str(revision_root/'assets'),'TUNETRAIL_LANGS_DIR':str(revision_root/'langs'),
            'TZ':'UTC','TUNETRAIL_FORCE_TZ':'UTC','TUNETRAIL_LOG_LEVEL':'error','TUNETRAIL_ENRICHMENT_ENABLED':'false'})
        output=args.output/f'{index}-{label}.json'
        result={'routes':{},'label':label}
        try:
            try:
                server.start()
            except RuntimeError:
                deadline=time.monotonic()+600
                while server.process.poll() is None and time.monotonic()<deadline:
                    try:
                        server.request('GET',WEB+'/health'); break
                    except OSError:
                        time.sleep(.2)
                else:
                    raise
            for name,route in [('year','/bench1/rewind?year=2023'),('month','/bench1/rewind?year=2023&month=6'),('other_profile','/bench2/rewind?year=2023'),('home','/bench1?period=all_time')]:
                def request():
                    started=time.perf_counter()
                    server.request('GET',route)
                    return (time.perf_counter()-started)*1000
                cold=request()
                warmups=[request() for _ in range(2)]
                samples=[request() for _ in range(args.samples)]
                result['routes'][name]={'cold_ms':cold,'warmups_ms':warmups,'samples_ms':samples,**percentiles(samples)}
                result['rss_kb']=int(subprocess.check_output(['ps','-o','rss=','-p',str(server.process.pid)],text=True).strip())
                result['routes'][name]['rss_kb']=result['rss_kb']
                output.write_text(json.dumps(result,indent=2)+'\n')
                print(index,label,name,result['routes'][name]['p95_ms'],flush=True)
            # Measure ingestion while a complete Rewind request occupies the same server.
            def ingest():
                values=[]
                for i in range(20):
                    started=time.perf_counter()
                    server.request('POST','/apis/listenbrainz/1/submit-listens',scrobble(int(time.time())-1000+i*4),token='fixture-api')
                    values.append((time.perf_counter()-started)*1000)
                return values
            with concurrent.futures.ThreadPoolExecutor() as pool:
                future=pool.submit(ingest)
                started=time.perf_counter();server.request('GET','/bench1/rewind?year=2023')
                result['rewind_during_ingest_ms']=(time.perf_counter()-started)*1000
                values=future.result();result['ingest']={'samples_ms':values,**percentiles(values)}
            output.write_text(json.dumps(result,indent=2)+'\n')
        finally:
            server.stop()

if __name__=='__main__':
    main()
