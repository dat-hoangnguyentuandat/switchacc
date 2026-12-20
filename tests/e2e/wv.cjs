const fs = require('fs'),
  cp = require('child_process'),
  path = require('path')
const file = 'ui/webui/window_windows.go'
const root = fs.mkdtempSync(path.join(__dirname, 'native-'))
const test = async () => {
  const wait = (ms) => new Promise((r) => setTimeout(r, ms))
  const $ = (s) => document.querySelector(s)
  try {
    for (let i = 0; i < 60 && !$('.settings-container select'); i++) await wait(120)
    await wait(400)
    const select = $('.settings-container select')
    await qaLog('initial ' + location.search + ' ' + select.value)
    select.value = 'light'
    select.dispatchEvent(new Event('change', { bubbles: true }))
    await wait(600)
    await qaLog('saved ' + (await (await fetch('/api/state')).json()).preferences.theme)
    for (const i of [0, 1, 2, 3, 5]) {
      document.querySelectorAll('nav .nav-item')[i].click()
      await wait(360)
      if (!document.querySelectorAll('nav .nav-item')[i].classList.contains('active')) {
        throw Error('Inactive tab ' + i)
      }
      await qaLog($('nav .active').title + ' ' + $('main').innerText.slice(0, 22))
    }
  } catch (e) {
    await qaLog('error ' + e.message)
  }
  await qaLog('done')
}
let src = fs
  .readFileSync(file, 'utf8')
  .replace(
    'w.Navigate(url)',
    [
      'w.Bind("qaLog",func(s string){fmt.Println(s);if s=="done"{w.Dispatch(func(){w.Terminate()})}})',
      'w.Init(' + JSON.stringify('window.addEventListener("DOMContentLoaded",' + test.toString() + ')') + ')',
      'w.Navigate(url)',
    ].join('\n'),
  )
fs.writeFileSync(path.join(__dirname, 'src', file), src)
cp.execFileSync('go', ['build', '-o', '../wv.exe', 'e2e.go'], {
  cwd: path.join(__dirname, 'src'),
  stdio: 'inherit',
})
for (let i = 0; i < 2; i++) {
  const r = cp.spawnSync(path.join(__dirname, 'wv.exe'), [], {
    cwd: root,
    env: {
      ...process.env,
      USERPROFILE: root,
      LOCALAPPDATA: root,
      APPDATA: root,
      SWITCHACC_DATA_DIR: root,
      CODEX_HOME: path.join(root, '.codex'),
      NATIVE_QA: '1',
      SWITCHACC_INITIAL_TAB: 'settings',
    },
    timeout: 22000,
    encoding: 'utf8',
    windowsHide: true,
  })
  console.log(r.status, r.stdout, r.stderr, r.error?.message)
  if (
    r.status !== 0 ||
    !r.stdout.includes('done') ||
    !r.stdout.includes('saved light') ||
    r.stdout.includes('error') ||
    (i === 1 && !r.stdout.includes('settings light'))
  ) {
    process.exitCode = 1
    break
  }
}
