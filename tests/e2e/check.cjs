const fs = require('fs'),
  path = require('path'),
  cp = require('child_process'),
  { once } = require('events'),
  { chromium } = require('playwright-core')
const root = fs.mkdtempSync(path.join(__dirname, 'run-')),
  env = {
    ...process.env,
    USERPROFILE: root,
    LOCALAPPDATA: root,
    APPDATA: root,
    SWITCHACC_DATA_DIR: path.join(root, 'data'),
    CODEX_HOME: path.join(root, '.codex'),
    NATIVE_QA: '0',
  }
let child,
  base,
  b,
  p,
  n = 0,
  fail = 0,
  step = ''
async function start() {
  child = cp.spawn(path.join(__dirname, 'offline.exe'), [], {
    cwd: root,
    env,
    windowsHide: true,
    stdio: ['pipe', 'pipe', 'inherit'],
  })
  base = String((await once(child.stdout, 'data', { signal: AbortSignal.timeout(15000) }))[0]).trim()
  if (!base.startsWith('http://127.0.0.1:')) throw Error(base)
}
async function stop() {
  if (child && child.exitCode === null) {
    child.stdin.end('\n')
    await once(child, 'exit')
  }
}
async function api(route, data, expected = 200) {
  const r = await fetch(base + 'api/' + route, {
    ...(data && { method: 'POST', body: JSON.stringify(data) }),
    signal: AbortSignal.timeout(6000),
  })
  if (r.status !== expected) throw Error(route + ' ' + r.status + ' ' + (await r.text()).slice(0, 120))
  return expected === 200 ? r.json() : null
}
function check(ok, msg) {
  n++
  if (!ok) fail++
  console.log(ok ? 'PASS' : 'FAIL', msg)
}
const loc = (s) => p.locator(s),
  click = (s) => loc(s).first().click(),
  title = (t) => click('button[title^="' + t + '"]'),
  nav = (i) => loc('nav .nav-item').nth(i).click(),
  close = () => click('.switchacc-modal-header button'),
  save = () => click('.switchacc-modal-footer .btn-primary')
async function act(route, fn) {
  step = route
  const [r] = await Promise.all([
    p.waitForResponse((r) => r.url() === base + 'api/' + route, { timeout: 5000 }),
    fn(),
  ])
  if (!r.ok()) throw Error(route + ' ' + r.status() + ' ' + (await r.text()))
  await p.waitForTimeout(280)
}
function auth(email) {
  return {
    auth_mode: 'chatgpt',
    tokens: {
      access_token: 'fake-a',
      refresh_token: 'fake-r',
      account_id: 'qa-' + email,
      id_token: 'e30.' + Buffer.from(JSON.stringify({ email })).toString('base64url') + '.test',
    },
  }
}
async function accounts(platform) {
  const ag = platform === 'antigravity',
    key = ag ? 'ag' : 'codex',
    email = key + '-test@example.com',
    state = async () => (await api('state'))[platform].find((a) => a.email === email)
  await nav(ag ? 2 : 1)
  await title('Thêm tài khoản')
  await loc('.switchacc-add-tab').nth(1).click()
  if (ag) {
    await loc('.switchacc-modal-body input').first().fill(email)
    await loc('.switchacc-modal-body input').nth(1).fill('qa-token')
  } else await loc('.switchacc-modal textarea').fill(JSON.stringify(auth(email)))
  await act(ag ? 'ag/import-token' : 'codex/import', save)
  await loc('.account-email').first().waitFor()
  check(
    (await state())?.email === email && (await loc('.account-email').first().innerText()) === email,
    key + ' import',
  )
  const s = loc('input[placeholder^="Tìm kiếm"]').first()
  await s.fill('nothinghere')
  await p.waitForTimeout(350)
  check((await loc('.account-email').count()) === 0, key + ' search empty')
  await s.fill('TEST')
  await loc('.account-email').first().waitFor()
  check((await loc('.account-email').count()) === 1, key + ' search uppercase')
  await s.fill('')
  for (const view of ['lưới', 'danh sách', 'thu gọn']) {
    await title('Chế độ ' + view)
    check(await loc('.account-email').first().isVisible(), key + ' ' + view)
  }
  await title('Ghi chú tài khoản')
  await loc('.switchacc-modal textarea').fill('Đã thử 漢字 🧪')
  await act('meta/note', save)
  check((await state()).note === 'Đã thử 漢字 🧪', key + ' note')
  await title('Chỉnh sửa thẻ')
  await loc('.switchacc-modal input').fill('Nhóm thử')
  await loc('.switchacc-modal input').press('Enter')
  await act('meta/tags', save)
  check((await state()).tags.includes('Nhóm thử'), key + ' tag')
  await title('Xuất JSON tài khoản này')
  const json = await loc('.switchacc-modal textarea').inputValue()
  check(JSON.parse(json).length === 1 && json.includes(email), key + ' export')
  const [d] = await Promise.all([p.waitForEvent('download'), save()])
  check(fs.readFileSync(await d.path(), 'utf8').replace(/^\uFEFF/, '') === json, key + ' download matches')
  await close()
  await act(key + '/toggle', () => title(ag ? 'Tắt khỏi' : 'Tắt tài khoản'))
  check((await state()).disabled === true, key + ' disabled API')
  check((await loc('.account-card.disabled').count()) === 1, key + ' disabled UI')
  await p.reload()
  await loc('.account-email').first().waitFor()
  check((await loc('.account-card.disabled').count()) === 1, key + ' disabled reload')
  if (!ag) await act(key + '/toggle', () => title('Bật tài khoản'))
  else
    console.log(
      'AG disk',
      fs
        .readdirSync(env.SWITCHACC_DATA_DIR + '/ag', { recursive: true })
        .filter((x) => x.endsWith('.json'))
        .map((x) => JSON.parse(fs.readFileSync(env.SWITCHACC_DATA_DIR + '/ag/' + x)).status),
    )
  await title('Xóa tài khoản')
  await p.keyboard.press('Escape')
  await loc('.switchacc-modal').waitFor({ state: 'hidden' })
  check(!!(await state()), key + ' cancel')
  await title('Xóa tài khoản')
  await act(key + '/delete', () => click('.switchacc-modal-footer .btn-danger'))
  check(!(await state()), key + ' delete')
  await title('Mở thùng rác')
  await loc('.switchacc-history-row').first().waitFor()
  await act('recycle-bin/restore', () => click('.switchacc-history-row .btn-primary'))
  check(
    (await state())?.note === 'Đã thử 漢字 🧪' && (await state()).tags.includes('Nhóm thử'),
    key + ' restore metadata',
  )
  await close()
}
async function main() {
  console.log(root)
  await start()
  b = await chromium.launch({ channel: 'msedge', headless: true })
  p = await b.newPage({ viewport: { width: 1360, height: 860 } })
  p.setDefaultTimeout(3500)
  p.on('pageerror', (e) => check(false, 'javascript ' + e.message))
  await p.goto(base)
  await loc('nav').first().waitFor()
  if (process.argv.includes('--boundaries')) {
    await edges()
  } else {
    for (const platform of ['codex', 'antigravity']) {
      try {
        await accounts(platform)
      } catch (e) {
        console.log(
          'BLOCKED',
          platform,
          step,
          e.message.slice(0, 300),
          (await loc('body').innerText()).slice(-330),
        )
        fail++
        await p.reload()
      }
    }
    await more()
  }
  console.log('CHECKS', n, 'FAILURES_OR_BLOCKS', fail)
  if (fail) process.exitCode = 1
}
async function more() {
  async function group(name, fn) {
    try {
      await fn()
    } catch (e) {
      console.log('BLOCKED', name, e.message.slice(0, 300), (await loc('body').innerText()).slice(-220))
      fail++
      await p.reload()
    }
  }
  const btn = (text) => p.getByRole('button', { name: text, exact: true }).first().click()
  const tabs = loc('.page-tabs .filter-tab')
  await group('tabs', async () => {
    for (const [i, count] of [
      [1, 6],
      [2, 5],
      [5, 3],
    ]) {
      await nav(i)
      check((await tabs.count()) === count, 'tabs ' + i)
      for (let j = 0; j < count; j++) {
        const t = tabs.nth(j)
        await t.click()
        await p.waitForTimeout(200)
        check(
          (await t.getAttribute('class')).includes('active') && (await loc('main').innerText()).length > 65,
          await t.innerText(),
        )
      }
    }
  })
  const rows = [
    ['codex', 1, 1, 'Thêm nhà cung cấp', 'codex/providers'],
    ['codex', 1, 2, '+ Tạo nhiệm vụ', 'wakeup-tasks'],
    ['codex', 1, 3, '+ Tạo phiên bản mới', 'instances'],
    ['antigravity', 2, 2, '+ Tạo phiên bản mới', 'instances'],
    ['antigravity', 2, 3, '+ Tạo nhiệm vụ', 'wakeup-tasks'],
  ]
  for (const [platform, i, j, text, route] of rows)
    await group(platform + route, async () => {
      await nav(i)
      await tabs.nth(j).click()
      await btn(text)
      const inputs = loc('.switchacc-modal input'),
        name = 'QA ' + platform + ' ' + j
      await inputs.first().fill(name)
      if (j === 1) {
        await inputs.nth(1).fill('https://example.invalid/v1')
        await inputs.nth(2).fill('test-key')
      }
      await act(route, save)
      check(
        (await api(route + '?platform=' + platform)).items.some((x) => x.name === name),
        name + ' saved',
      )
      check((await loc('main').innerText()).includes(name), name + ' visible')
    })
  const mcp = async () => (await api('mcp')).items.find((x) => x.name === 'qa-local')
  await group('MCP', async () => {
    await nav(3)
    await btn('Thêm MCP')
    const inputs = loc('.switchacc-modal input')
    await inputs.first().fill('qa-local')
    await inputs.nth(1).fill('qa-executable')
    await inputs.nth(2).fill('one two')
    await act('mcp', save)
    let row = loc('.settings-group').filter({ hasText: 'qa-local' })
    check((await mcp()).targets.length === 3, 'MCP all targets')
    for (const enabled of [false, true]) {
      await act('mcp', () => row.locator('.slider').click())
      check((await mcp()).enabled === enabled, 'MCP enabled=' + enabled)
    }
    await act('mcp', () => row.getByText('codex', { exact: true }).click())
    check(!(await mcp()).targets.includes('codex'), 'MCP target removed')
    await row.locator('[title="Chỉnh sửa"]').click()
    await inputs.nth(2).fill('three four')
    await act('mcp', save)
    check((await mcp()).args.join(',') === 'three,four', 'MCP edit')
    await loc('input[placeholder^="Tìm kiếm máy"]').fill('zzz')
    check((await row.count()) === 0, 'MCP search')
  })
  await group('logs', async () => {
    await nav(4)
    await title('Làm mới nhật ký')
    await p.waitForTimeout(500)
    check((await loc('.switchacc-modal').innerText()).includes('qa-local'), 'logs MCP activity')
    await loc('.switchacc-modal-header button').last().click()
  })
  await group('prefs', async () => {
    await nav(5)
    await tabs.first().click()
    const sel = loc('.settings-container select')
    for (const lang of ['en', 'zh', 'vi']) {
      await act('preferences', () => sel.nth(1).selectOption(lang))
      check(
        (await api('state')).preferences.language === lang &&
          (await loc('nav .active').getAttribute('title')) ===
            { vi: 'Cài đặt', en: 'Settings', zh: '设置' }[lang],
        lang + ' live translation',
      )
    }
    await act('preferences', () => sel.first().selectOption('light'))
    for (let i = 0; i < 4; i++)
      await act('preferences', () => loc('.settings-container .slider').nth(i).click())
    for (const i of [1, 2]) {
      await nav(i)
      await loc('.account-email').first().waitFor()
      check(!(await loc('.account-email').first().innerText()).includes('-test@'), 'masked ' + i)
    }
  })
  await p.goto('about:blank')
  await stop()
  await start()
  await p.goto(base)
  const st = await api('state'),
    pref = st.preferences
  check(
    pref.theme === 'light' &&
      pref.maskEmails &&
      pref.alwaysOnTop &&
      !pref.agAutoSwitch &&
      !pref.codexAutoSwitch,
    'all preferences after restart',
  )
  for (const [platform, i, j, text, route] of rows)
    check(
      (await api(route + '?platform=' + platform)).items?.some((x) => x.name === 'QA ' + platform + ' ' + j),
      platform + ' ' + route + ' restart',
    )
  for (const k of ['codex', 'antigravity'])
    check(
      st[k].some((x) => x.note === 'Đã thử 漢字 🧪' && x.tags.includes('Nhóm thử')),
      k + ' account restart',
    )
  await group('MCP delete', async () => {
    await nav(3)
    const row = loc('.settings-group').filter({ hasText: 'qa-local' })
    check((await mcp())?.args.join(',') === 'three,four', 'MCP after restart')
    await row.locator('[title="Xóa máy chủ MCP"]').click()
    await act('mcp', () => click('.switchacc-modal-footer .btn-danger'))
    check(!(await mcp()), 'MCP deleted')
  })
  await dataChecks()
  await switching()
  await extra()
}
async function dataChecks() {
  const today = new Date(),
    yesterday = new Date(today.getTime() - 86400000)
  for (const platform of ['codex', 'antigravity']) {
    const cx = platform === 'codex',
      file = path.join(
        root,
        cx
          ? '.codex/sessions/QA.jsonl'
          : '.gemini/antigravity/brain/QA/.system_generated/logs/transcript.jsonl',
      )
    fs.mkdirSync(path.dirname(file), { recursive: true })
    const lines = [yesterday, today].map((date, i) =>
      JSON.stringify(
        cx
          ? {
              timestamp: date,
              type: 'event_msg',
              payload: {
                type: 'token_count',
                model: 'model-' + i,
                info: {
                  last_token_usage: {
                    input_tokens: 100,
                    cached_input_tokens: 20,
                    output_tokens: 30,
                    reasoning_output_tokens: 5,
                    total_tokens: 130,
                  },
                },
              },
            }
          : {
              created_at: date,
              input_tokens: 80,
              output_tokens: 30,
              cache_read_tokens: 20,
              model: 'model-' + i,
            },
      ),
    )
    fs.writeFileSync(file, lines.join('\ninvalid\n') + '\n')
    for (const range of ['today', '7d']) {
      const out = await api('token-usage?platform=' + platform + '&range=' + range + '&force=1'),
        k = range === 'today' ? 1 : 2
      console.log('usage', platform, range, out.totalTokens, out.daily?.length, out.byModel?.length)
      check(out.turns === k && out.cacheTotal === 20 * k, platform + ' turns and cache ' + range)
      check(out.totalTokens === 130 * k, platform + ' total ' + range)
      check(out.daily?.length === k && out.byModel?.length === k, platform + ' days and models ' + range)
    }
  }
  for (const [route, data] of [
    ['ag/import-token', {}],
    ['ag/import-batch', { raw: 'garbage' }],
    ['codex/import', { rawJson: '[]' }],
    ['codex/import', { rawJson: 'not json' }],
    ['mcp', { action: 'save', name: '' }],
  ]) {
    await api(route, data, 400)
    check(true, route + ' invalid input rejected')
  }
  await api('ag/import-batch', { raw: 'one@example.com|test\ntwo@example.com,other' })
  await api('codex/import', { rawJson: JSON.stringify([auth('one@example.com'), auth('two@example.com')]) })
  for (const key of ['ag', 'codex']) {
    const ids = ['one@example.com', 'two@example.com'],
      platform = key === 'ag' ? 'antigravity' : 'codex'
    const out = await api(key + '/export', { ids })
    check(
      out.count === 2 && JSON.parse(out.json).every((a) => ids.includes(a.email)),
      key + ' batch import and selected export',
    )
    for (const id of ids) await api(key + '/delete', { email: id, id })
    check((await api('recycle-bin?platform=' + platform)).items.length === 2, key + ' recycle two')
  }
  await api('recycle-bin/purge', { platform: 'codex', emptyAll: true })
  const state = await api('state')
  check(state.agRecycleCount === 2 && state.codexRecycleCount === 0, 'purge isolated by platform')
}

main()
  .catch((e) => {
    console.error(e)
    process.exitCode = 2
  })
  .finally(async () => {
    await b?.close()
    await stop()
  })

async function switching() {
  await api('preferences', { maskEmails: false })
  const id = 'qa-switch@example.com',
    other = 'codex-test@example.com'
  const active = path.join(env.SWITCHACC_DATA_DIR, 'test-session/auth.json')
  await p.goto(base + '?tab=codex')
  await title('Thêm tài khoản')
  await loc('.switchacc-add-tab').nth(2).click()
  await loc('input[type=file]')
    .first()
    .setInputFiles({
      name: 'auth.json',
      mimeType: 'application/json',
      buffer: Buffer.from(JSON.stringify(auth(id))),
    })
  await loc('.account-card').filter({ hasText: id }).waitFor()
  check(
    (await api('state')).codex.some((x) => x.email === id),
    'import via file',
  )
  await click('.switchacc-select-all input')
  await click('.switchacc-batch-actions button:nth-of-type(2)')
  check(JSON.parse(await loc('.switchacc-modal textarea').inputValue()).length === 2, 'batch selected export')
  await close()
  await click('.switchacc-select-all input')
  for (const email of [id, other, id]) {
    const card = loc('.account-card').filter({ hasText: email })
    await act('codex/switch', () => card.locator('button[title^="Chuyển sang"]').click())
    check(JSON.parse(fs.readFileSync(active)).tokens.account_id === 'qa-' + email, 'switch file ' + email)
    check((await api('state')).codex.find((x) => x.isCurrent)?.email === email, 'switch state ' + email)
    check((await card.getAttribute('class')).split(' ').includes('current'), 'switch UI ' + email)
  }
  await api('codex/switch', { id: 'absent@example.com' }, 500)
  check(JSON.parse(fs.readFileSync(active)).tokens.account_id === 'qa-' + id, 'failed switch preserves file')
  await p.goto('about:blank')
  await stop()
  await start()
  await p.goto(base + '?tab=codex')
  check((await api('state')).codex.find((x) => x.isCurrent)?.email === id, 'current after restart')
  const hist = (await api('history?platform=codex')).items
  check(hist.length === 4 && hist.filter((x) => x.success).length === 3, 'switch history restart')
  await title('Lịch sử chuyển')
  await loc('.switchacc-modal').waitFor()
  check((await loc('.switchacc-modal').innerText()).includes('absent@example.com'), 'failed switch in dialog')
  await close()
  await api('history/clear', { platform: 'codex' })
  check(!(await api('history?platform=codex')).items?.length, 'clear history')
  await api('codex/delete', { id }, 500)
  check((await api('state')).codexRecycleCount === 0, 'rejected active delete leaves bin empty')
  await api('codex/toggle', { id: other, disabled: true })
  await api('codex/toggle', { id: other, disabled: true })
  check((await api('state')).codex.find((x) => x.email === other).disabled, 'repeated disable')
  for (const [i, w, h] of [
    [1, 1024, 680],
    [2, 1024, 680],
    [3, 900, 620],
    [5, 900, 620],
  ]) {
    await p.setViewportSize({ width: w, height: h })
    await nav(i)
    check(
      await p.evaluate(
        () =>
          document.documentElement.scrollWidth <= innerWidth &&
          document.querySelector('nav .active') !== null,
      ),
      'outer width ' + w + ' nav ' + i,
    )
  }
}

async function extra() {
  const settings = 'ag/desktop-settings',
    defaults = await api(settings)
  const patch = {
    antigravity_desktop_layout: 'knowledge_work',
    antigravity_desktop_permission: 'turbo',
    antigravity_desktop_quota_capsule_enabled: false,
    antigravity_desktop_chinese_enabled: true,
  }
  await api(settings, patch)
  check(
    Object.entries(await api(settings)).every(([k, v]) => patch[k] === v),
    'desktop settings update',
  )
  const reset = await api(settings, { restoreDefaults: true })
  console.log('desktop defaults', defaults, reset)
  check(JSON.stringify(defaults) === JSON.stringify(reset), 'restore defaults matches clean installation')
  const task = (await api('wakeup-tasks?platform=codex')).items[0]
  const changed = await api('wakeup-tasks', {
    action: 'update',
    id: task.id,
    platform: 'codex',
    model: 'qa-model',
    accounts: ['new@example.com'],
    name: 'Updated',
    prompt: 'Test',
  })
  const updated = changed.items.find((x) => x.id === task.id)
  check(updated.name === 'Updated' && updated.prompt === 'Test', 'update task name prompt')
  check(
    updated.model === 'qa-model' && updated.accounts[0] === 'new@example.com',
    'update task model and accounts',
  )
  const r = await fetch(base + 'api/wakeup-tasks', {
    method: 'POST',
    body: JSON.stringify({ platform: 'codex', action: 'run', id: 'missing' }),
  })
  check(!r.ok || !(await r.json()).ok, 'reject nonexistent wakeup')
  for (const platform of ['codex', 'antigravity']) {
    const created = await api('groups', {
      action: 'create',
      platform,
      name: 'Nhóm A',
      accounts: ['one@example.com'],
    })
    check(created.items.length === 1 && created.items[0].platform === platform, 'group creation ' + platform)
    check(
      (await api('groups', { action: 'delete', platform, id: created.items[0].id })).items.length === 0,
      'group delete ' + platform,
    )
    const inst = (await api('instances?platform=' + platform)).items.find((x) => x.name.startsWith('QA '))
    const dup = (await api('instances', { action: 'duplicate', platform, id: inst.id })).items.find(
      (x) => x.name.startsWith(inst.name) && x.id !== inst.id,
    )
    check(dup && dup.id !== inst.id, platform + ' duplicate distinct id')
    check(dup && dup.dataDir !== inst.dataDir && fs.existsSync(dup.dataDir), platform + ' separate profile')
    const out = await api('instances', { action: 'delete', platform, id: dup.id })
    check(
      out.items.some((x) => x.id === inst.id) && !out.items.some((x) => x.id === dup.id),
      platform + ' delete only duplicate',
    )
  }
  const testEmail = 'save-fail@example.com'
  await api('codex/import', { rawJson: JSON.stringify(auth(testEmail)) })
  await api('codex/delete', { id: testEmail })
  const bin = async () => (await api('recycle-bin?platform=codex')).items.find((x) => x.email === testEmail)
  const item = await bin(),
    block = path.join(env.SWITCHACC_DATA_DIR, 'cx', testEmail + '.json')
  fs.mkdirSync(block)
  const result = await fetch(base + 'api/recycle-bin/restore', {
    method: 'POST',
    body: JSON.stringify({ id: item.id }),
  })
  const ok = result.ok && (await result.json()).ok
  fs.rmdirSync(block)
  const restored = (await api('state')).codex.some((x) => x.email === testEmail)
  console.log('restore disk failure', result.status, ok, restored, !!(await bin()))
  check(!ok && !restored && !!(await bin()), 'failed save keeps recoverable item and reports failure')
  const many = Array.from({ length: 21 }, (_, i) => auth('page-' + i + '@example.com'))
  await api('codex/import', { rawJson: JSON.stringify(many) })
  await p.setViewportSize({ width: 1360, height: 860 })
  await p.goto(base + '?tab=codex')
  await loc('.account-email').first().waitFor()
  const search = loc('input[placeholder^="Tìm kiếm"]').first()
  await search.fill('page-')
  await p.waitForTimeout(400)
  const size = loc('.pagination-container select'),
    prev = loc('.pagination-btn').first(),
    next = loc('.pagination-btn').last(),
    cards = loc('.account-card:has(.account-email)')
  await size.selectOption('10')
  check((await cards.count()) === 10 && (await prev.isDisabled()), 'first page')
  await next.click()
  check((await cards.count()) === 10, 'second page')
  await next.click()
  check((await cards.count()) === 1 && (await next.isDisabled()), 'last page')
  await prev.click()
  await search.fill('page-20@')
  await p.waitForTimeout(350)
  check((await cards.count()) === 1 && (await prev.isDisabled()), 'filter resets pagination')
  await search.fill('page-')
  await size.selectOption('50')
  await p.waitForTimeout(350)
  check((await cards.count()) === 21, 'large page')
  await p.reload()
  await loc('.account-email').first().waitFor()
  check((await size.inputValue()) === '50', 'page size reload')
  await p.goto(base + '?tab=codex&sub=providers')
  await loc('.page-tabs .active').waitFor()
  check((await loc('.page-tabs .active').innerText()).includes('Nhà cung cấp'), 'initial tab and subtab')
}

async function edges() {
  await api('codex/import-local', {}, 404)
  check((await api('state')).codex.length === 0, 'local import rejects missing session')
  const session = path.join(env.SWITCHACC_DATA_DIR, 'test-session', 'auth.json')
  fs.mkdirSync(path.dirname(session), { recursive: true })
  fs.writeFileSync(session, JSON.stringify(auth('local@example.com')))
  await api('codex/import-local', {})
  check(
    (await api('state')).codex.some((x) => x.email === 'local@example.com'),
    'local valid session',
  )
  for (const k of ['ag', 'codex']) {
    const platform = k === 'ag' ? 'antigravity' : 'codex',
      emails = Array.from({ length: 21 }, (_, i) => 'edge-' + i + '@example.com')
    await api(
      k + (k === 'ag' ? '/import-batch' : '/import'),
      k === 'ag'
        ? { raw: emails.map((x) => x + '|qa').join('\n') }
        : { rawJson: JSON.stringify(emails.map(auth)) },
    )
    await p.goto(base + '?tab=' + platform)
    await loc('.account-email').first().waitFor()
    const fixture = await api('state')
    const gateway = loc('.switchacc-gateway-card')
    check((await gateway.locator('.card-action-btn').count()) === 7, k + ' original gateway actions')
    check((await gateway.locator('.switchacc-gw-row').count()) === 3, k + ' original gateway layout')
    await gateway.locator('.card-action-btn').first().click()
    const modal = loc('.switchacc-modal')
    const rows = modal.locator('label:has(input[type=checkbox]):has(span[title])')
    const firstRow = rows.first()
    const member = await firstRow.locator('span').first().innerText()
    await firstRow.locator('..').locator('select').first().selectOption('high')
    await rows.nth(1).locator('input').uncheck()
    await act('account-pool', save)
    await modal.waitFor({ state: 'hidden' })
    await p.reload()
    await gateway.waitFor()
    const prefs = (await api('state')).preferences
    const pool = k === 'ag' ? prefs.agPool : prefs.codexPool
    check(pool[member.toLowerCase()] === 'high' && Object.keys(pool).length === fixture[platform].length - 1, k + ' saved pool and priority')
    await gateway.locator('.card-action-btn').first().click()
    check(!(await rows.nth(1).locator('input').isChecked()), k + ' selection restored')
    await close()
    const s = loc('input[placeholder^="Tìm kiếm"]').first()
    await s.fill('edge-')
    await loc('.pagination-container select').selectOption('10')
    await loc('.pagination-btn').last().click()
    await s.fill('edge-20@')
    await p.waitForTimeout(500)
    console.log(
      k,
      await loc('.pagination-info').innerText(),
      await loc('.pagination-page').innerText(),
      await loc('.account-email').count(),
    )
    check((await loc('.account-email').count()) === 1, k + ' results after filter on page 2')
    const id = emails[0]
    await api('meta/note', { id, platform, note: 'QA' })
    await api('meta/tags', { id, platform, tags: ['Alpha'] })
    const out = await api(k + '/export', { ids: [id] })
    await api('meta/note', { id, platform, note: '' })
    await api('meta/tags', { id, platform, tags: [] })
    await api(
      k + (k === 'ag' ? '/import-batch' : '/import'),
      k === 'ag' ? { raw: out.json } : { rawJson: out.json },
    )
    const rec = (await api('state'))[platform].find((x) => x.email === id)
    console.log(k, 'metadata in export', out.json.includes('Alpha'), 'after import', rec.note, rec.tags)
    check(rec.note === 'QA' && rec.tags.includes('Alpha'), k + ' export/import preserves metadata')
  }
}
