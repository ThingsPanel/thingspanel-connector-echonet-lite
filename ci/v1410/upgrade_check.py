#!/usr/bin/env python3
from lab_api import *
import datetime,sys,hashlib
admin,tenant=init()
info=read_private('p001-bound-ids.json')['ECHONET_METER']
assert 'device_class' not in json.loads(info['voucher'])
def ts(v):
    if isinstance(v,(int,float)):return v/1000 if v>1e11 else v
    return datetime.datetime.fromisoformat(v.replace('Z','+00:00')).timestamp()
def entry():
    return next(e for e in api('GET','/api/v1/plugin/catalog',admin) if e['id']=='echonet-lite')
def until(f):
    for _ in range(40):
        try:
            v=f()
            if v:return v
        except (AssertionError,RuntimeError,KeyError,TypeError,StopIteration,ValueError,urllib.error.URLError) as e:
            import traceback
            frame=traceback.extract_tb(e.__traceback__)[-1]
            print("DIAG upgrade poll",type(e).__name__,frame.name,frame.lineno,flush=True)
        time.sleep(5)
    raise RuntimeError('upgrade gate deadline')
def discovery():
    d=api('GET','/api/v1/service/access/device/list',tenant,query={'voucher':info['voucher'],'page':1,'page_size':10})
    return next(r for r in d['list'] if r['device_number']==info['device_number'])
def online():
    d=api('GET','/api/v1/device/online/status/'+info['device_id'],tenant)
    return d.get('is_online')==1 and d.get('device_status')==1
def record():
    d=api('GET','/api/v1/telemetry/datas/current/'+info['device_id'],tenant)
    if not isinstance(d,list):raise ValueError("current data unavailable")
    return next(r for r in d if r.get('device_id')==info['device_id'] and r.get('key')=='instantaneous_power_w' and r.get('ts') is not None)
def hist():
    now=int(time.time())
    rows=api('GET','/api/v1/telemetry/datas/history',tenant,query={'device_id':info['device_id'],'key':'instantaneous_power_w','start_time':now-900,'end_time':now+2})
    if not isinstance(rows,list):raise ValueError('history unavailable')
    return [r for r in rows if r.get('device_id')==info['device_id'] and r.get('key')=='instantaneous_power_w' and r.get('ts') is not None]
def dev():
    d=api('GET','/api/v1/device/detail/'+info['device_id'],tenant)
    if not isinstance(d,dict):raise ValueError('device detail absent')
    assert d.get('id')==info['device_id']
    return d
phase=sys.argv[1]
if phase=='before':
    e=entry()['installation'];assert e['state']=='enabled' and e['version']=='1.0.0'
    def capture():
        if not online():
            print('DIAG old meter offline',flush=True);return False
        r=record()
        if r['value']!=-125:print('DIAG old meter exact value mismatch',flush=True);return False
        h=max((r for r in hist() if r['value']==-125),key=lambda r:ts(r['ts']))
        print('DIAG old meter current/history present',flush=True)
        d=dev();disc=discovery()
        print('DIAG old meter current/history present',flush=True)
        # The exact old image omits external number in protocol_config, so old CE's
        # UI flag is false even though telemetry is bound. Never rebind for this test.
        return {'installation_id':e['id'],'generation':e['generation'],'sample':h['ts'],'device_id':info['device_id'],'voucher':info['voucher'],'protocol_config':d['protocol_config'],'device_number':d['device_number'],'discovery_is_bind':bool(disc.get('is_bind'))}
    prior=until(capture);save_private('upgrade-prior.json',prior)
elif phase=='apply':
    old=read_private('upgrade-prior.json');e=until(lambda:entry() if entry()['version']=='1.1.0' else None)
    assert e['installation']['id']==old['installation_id']
    r=api('PUT','/api/v1/plugin/installs/'+old['installation_id']+'/config',admin,{'config':{}});assert r['id']==old['installation_id']
    def ready():
        v=api('GET','/api/v1/plugin/installs/'+old['installation_id'],admin)
        return v.get('state')=='enabled' and v.get('version')=='1.1.0' and v['generation']>old['generation']
    until(ready)
elif phase=='after':
    old=read_private('upgrade-prior.json');assert info['device_id']==old['device_id'] and info['voucher']==old['voucher']
    def check():
        d=dev();disc=discovery();r=record()
        assert online() and r['value']==-125 and ts(r['ts'])>ts(old['sample'])
        assert d['device_number']==old['device_number'] and d['protocol_config']==old['protocol_config']
        assert json.loads(disc['protocol_config'])['device_number']==disc['device_number']
        assert bool(disc.get('is_bind'))==old['discovery_is_bind']
        assert any(abs(ts(i['ts'])-ts(old['sample']))<.001 and i['value']==-125 for i in hist())
        return True
    until(check)
    api('DELETE','/api/v1/device/'+info['device_id'],tenant);until(lambda:not bool(discovery().get('is_bind')))
else:raise ValueError('invalid phase')
