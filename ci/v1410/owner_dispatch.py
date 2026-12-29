from lab_api import *
import subprocess
admin,tenant=init()
device=read_private('echonet-control-fixture.json')['device_id']
sim=os.environ['TP819_PROJECT']+'-simulator'
def fixture():
 return json.loads(subprocess.check_output(['docker','exec',sim,'wget','-qO-','http://127.0.0.1:8080/fixture-state']))
assert fixture()=={'on':False,'mode':67,'temperature':24,'writes':0,'freeze':False}
for _ in range(40):
 try:
  st=api('GET','/api/v1/device/online/status/'+device,tenant)
  if st['is_online']==1 and st['device_status']==1:break
 except RuntimeError:pass
 time.sleep(5)
else:raise RuntimeError('fixture not online')
time.sleep(35)
def cmd(method,params,key,want):
 body={'device_id':device,'identify':method,'value':json.dumps(params),'idempotency_key':key,'ack_timeout_seconds':30,'expires_at':int((time.time()+90)*1000)}
 mid=api('POST','/api/v1/command/datas/pub',tenant,body)['message_id']
 for _ in range(55):
  status=api('GET','/api/v1/command/datas/status/'+mid,tenant)['status']
  if status in ('device_reported_success','device_reported_failure','failed','expired','cancelled'):
   assert status==want,(method,status,want);return body,mid
  time.sleep(1)
 raise RuntimeError('receipt timeout')
body,mid=cmd('set_power',{'on':True},'echonet-power-one','device_reported_success')
assert fixture()=={'on':True,'mode':67,'temperature':24,'writes':1,'freeze':False}
assert api('POST','/api/v1/command/datas/pub',tenant,body)['message_id']==mid and fixture()['writes']==1
print('PASS ECHONET broker-routed power readback and duplicate suppression',flush=True)
cmd('set_mode',{'mode':'cool'},'echonet-mode-one','device_reported_success')
assert fixture()['mode']==66 and fixture()['writes']==2
print('PASS ECHONET mode readback and platform ACK',flush=True)
cmd('set_temperature',{'temperature_c':23},'echonet-temperature-one','device_reported_success')
assert fixture()['temperature']==23 and fixture()['writes']==3
print('PASS ECHONET model-limited temperature and platform ACK',flush=True)
subprocess.check_output(['docker','exec',sim,'wget','-qO-','--post-data=','http://127.0.0.1:8080/freeze'])
cmd('set_temperature',{'temperature_c':25},'echonet-no-change','device_reported_failure')
assert fixture()['temperature']==23 and fixture()['writes']==4
print('PASS ECHONET ACK without physical state change rejected',flush=True)
