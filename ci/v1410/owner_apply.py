from lab_api import *
admin,tenant=init()
old=read_private('p001-install-evidence.json')
def entry():return next(e for e in api('GET','/api/v1/plugin/catalog',admin) if e['id']=='echonet-lite')
for i in range(40):
 e=entry()
 if e['version']=='1.1.1':break
 time.sleep(3)
else:raise RuntimeError('catalog update timeout')
assert e['installation']['id']==old['id']
r=api('PUT','/api/v1/plugin/installs/'+old['id']+'/config',admin,{'config':{}})
for i in range(60):
 r=api('GET','/api/v1/plugin/installs/'+old['id'],admin)
 if r['state']=='enabled' and r['version']=='1.1.1' and r['generation']>old['generation']:break
 if r['state']=='failed':raise RuntimeError('allowlist install failed')
 time.sleep(3)
else:raise RuntimeError('allowlist install timeout')
