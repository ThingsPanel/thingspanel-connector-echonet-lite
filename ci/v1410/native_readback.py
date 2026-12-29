from lab_api import *
r=read_private('native-import-bind.json'); ident=r['device_id']; token=r['token']
expected={'power_on':False,'mode':'heat','target_temperature_c':24,'room_temperature_c':-5}
for _ in range(46):
 try:
  data=api('GET','/api/v1/telemetry/datas/current/'+ident,token)
  actual={v['key']:v['value'] for v in data if v.get('ts') is not None}
  if all(actual.get(k)==v for k,v in expected.items()):break
 except RuntimeError:pass
 time.sleep(5)
else:raise RuntimeError('imported model telemetry timeout')
for k,v in expected.items():
 now=int(time.time())
 rows=api('GET','/api/v1/telemetry/datas/history',token,query={'device_id':ident,'key':k,'start_time':now-300,'end_time':now+2})
 assert any(r['key']==k and r['value']==v for r in rows)
print('PASS ECHONET actual imported native model binding, 4 exact telemetry and history points')
