const fs = require('fs'),
  path = require('path'),
  cp = require('child_process')
const src = path.join(__dirname, 'src')
const write = (file, s) => fs.writeFileSync(path.join(src, file), s)
const server = 'ui/webui/server.go',
  overview = 'internal/engines/antigravity/manager/overview.go'
let go = fs.readFileSync(overview, 'utf8'),
  i = go.indexOf(
    'cands, cerr := m.readCredentialCandidates()',
    go.indexOf('func (m *AccountManager) SyncAndGetAccountStates'),
  ),
  j = go.indexOf('itemsByEmail :=', i)
if (i < 0 || j < i) throw Error('unexpected overview')
write(
  overview,
  go.slice(0, i) +
    'var warningCodes, warnings, newlyCaptured []string;var serverInfo *connector.ServerInfo;activeEmail,idSource,lsRunning:="","offline",false;' +
    go.slice(j),
)
go = fs
  .readFileSync(server, 'utf8')
  .replace(
    'b.initEngines()',
    [
      'root:=os.Getenv("SWITCHACC_DATA_DIR"); if root==""{panic("missing test root")}',
      'b.agStoreDir=filepath.Join(root,"ag");b.cxStoreDir=filepath.Join(root,"cx")',
      'b.agMgr,err=agmgr.NewAccountManager(b.agStoreDir);if err!=nil{panic(err)}',
      'b.cxStore,err=cxstore.NewAccountStore(b.cxStoreDir);if err!=nil{panic(err)}',
      'active:=filepath.Join(root,"test-session","auth.json");gate:=&cxmodel.Coordinator{};rel:=cxrel.NewSessionReloader(b.cxStore,active,offlineDesktop{},gate);b.cxSwitchSvc,err=cxswitch.NewService(cxswitch.Config{AppContext:b.ctx,Reloader:rel,LegacyIPCProbeFn:func(context.Context)bool{return false}});if err!=nil{panic(err)};b.cxMgr,err=cxmgr.NewAccountManager(cxmgr.AccountManagerConfig{Store:b.cxStore,Switcher:b.cxSwitchSvc,Reloader:rel,Gate:gate,ActiveAuthPath:active});if err!=nil{panic(err)}',
    ].join('\n'),
  )
  .replace('6 * time.Second', '3600 * time.Second')
if (!go.includes('offlineDesktop{}') || go.includes('b.initEngines()')) throw Error('unexpected bootstrap')
write(server, go)
write(
  'ui/webui/offline.go',
  [
    'package webui',
    'import("context";"switchacc/internal/engines/codex/reloader")',
    'type offlineDesktop struct{reloader.DesktopLifecycle}',
    'func(offlineDesktop) IsRunning(context.Context)(bool,int,error){return false,0,nil}',
    '',
  ].join('\n'),
)
write(
  'e2e.go',
  [
    'package main',
    'import ("switchacc/ui/webui";"os";"fmt";"bufio")',
    'func main(){if os.Getenv("NATIVE_QA")=="1"{if e:=webui.Run();e!=nil{panic(e)};return}',
    'b:=webui.NewBackend();defer b.Close();url,e:=b.StartHTTP();if e!=nil{panic(e)};fmt.Println(url);bufio.NewReader(os.Stdin).ReadString(10)}',
  ].join('\n'),
)
cp.execFileSync('go', ['build', '-o', '../offline.exe', 'e2e.go'], { cwd: src, stdio: 'inherit' })
