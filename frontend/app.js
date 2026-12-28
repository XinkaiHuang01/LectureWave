'use strict'

const $ = id => document.getElementById(id)
const paths = {
  audio: '<path d="M3 10v4m4-7v10m5-14v18m5-14v10m4-7v4"/>',
  plus: '<path d="M5 12h14M12 5v14"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  'chevron-left': '<path d="m15 6-6 6 6 6"/>',
  wave: '<path d="M2 12h3l2-5 3 10 3-14 3 17 2-8h4"/>',
  layout: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M9 9v11"/>',
  layers: '<path d="m12 3 9 5-9 5-9-5 9-5Zm-9 9 9 5 9-5M3 16l9 5 9-5"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1-1.8 1.8-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5v.2h-2.6v-.2a1.7 1.7 0 0 0-1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1-1.8-1.8.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1h-.2v-2.6h.2a1.7 1.7 0 0 0 1.5-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1L9.4 6l.1.1a1.7 1.7 0 0 0 1.9.3 1.7 1.7 0 0 0 1-1.5v-.2H15v.2a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1 1.8 1.8-.1.1a1.7 1.7 0 0 0-.3 1.9 1.7 1.7 0 0 0 1.5 1h.2v2.6h-.2a1.7 1.7 0 0 0-1.5 1.6Z" transform="translate(-1.4 -.4)"/>',
  shield: '<path d="M12 22s7-3.5 7-10V5l-7-3-7 3v7c0 6.5 7 10 7 10Z"/><path d="m9 12 2 2 4-4"/>',
  'chevron-right': '<path d="m9 6 6 6-6 6"/>',
  video: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m10 9 5 3-5 3V9Z"/>',
  sliders: '<path d="M5 3v4m0 4v10M12 3v10m0 4v4m7-18v6m0 4v8M3 9h4m3 6h4m3-4h4"/>',
  folder: '<path d="M3 17V6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
  play: '<path d="m8 5 12 7-12 7V5Z"/>',
  search: '<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 4 4"/>',
  close: '<path d="m6 6 12 12M6 18 18 6"/>',
  refresh: '<path d="M20 7v5h-5M4 17v-5h5"/><path d="M5.7 8a7 7 0 0 1 11.6-2l2.7 3M4 15l2.7 3a7 7 0 0 0 11.6-2"/>',
  download: '<path d="M12 3v12m-4-4 4 4 4-4M4 17v3h16v-3"/>',
}
function decorate(root = document) {
  for (const icon of root.querySelectorAll('[data-icon]')) {
    const path = paths[icon.dataset.icon]
    if (path) icon.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true">' + path + '</svg>'
  }
}
function element(tag, className, text) {
  const el = document.createElement(tag)
  if (className) el.className = className
  if (text !== undefined) el.textContent = text
  return el
}
function feedback(id, message = '', problem = false) {
  const el = $(id)
  delete el.dataset.transient
  if (id === 'records-feedback') el.removeAttribute('tabindex')
  el.textContent = message
  el.hidden = !message
  el.classList.toggle('problem', problem)
}

function queueFeedback(message) {
  feedback('records-feedback', message)
  $('records-feedback').dataset.transient = 'true'
}

async function api(path, options) {
  if (options?.signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  const result = await window.mygo.call('Desktop.Request', path, options?.method || 'GET',
    options?.body ? JSON.parse(options.body) : null)
  if (options?.signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  return result
}
const post = (path, body, signal) => api(path, {
  method: 'POST',
  headers: body ? { 'Content-Type': 'application/json' } : {},
  body: body ? JSON.stringify(body) : undefined,
  signal,
})

let config = {}
let jobs = []
let filter = 'all'
let pending = []
let uploading = false
let choosing = false
let refreshing
let refreshAgain = false
const pendingActions = new Set()
const selectedJobs = new Set()
let lastSelectedId
let batchBusy = false
const mediaExtension = /\.(mp4|mov|m4v|mkv|webm|avi|flv|ts|mts|m2ts|mpg|mpeg|wmv|mp3|wav|m4a|aac|flac|ogg|opus|wma)$/i
const states = {
  queued: '等待处理', extracting: '提取音轨', sending: '上传音轨', submitting: '提交任务',
  recognizing: '云端识别', canceled: '已取消', closed: '本地已结束', uncertain: '待核查', done: '已完成', failed: '失败',
}
const transcriptionStages = ['extracting', 'sending', 'submitting', 'recognizing']
const active = new Set(['queued', ...transcriptionStages])
const duration = seconds => {
  if (!Number.isFinite(seconds)) return '—'
  const h = Math.floor(seconds / 3600)
  const m = Math.floor(seconds / 60) % 60
  const s = Math.floor(seconds) % 60
  return (h ? h + ':' : '') + String(m).padStart(2, '0') + ':' + String(s).padStart(2, '0')
}
const bytes = size => size < 1024 ** 2 ? Math.max(1, Math.round(size / 1024)) + ' KB' : (size / 1024 ** 2).toFixed(1) + ' MB'

function paintConfig() {
  $('connection').classList.toggle('ready', Boolean(config.ready))
  $('connection-label').textContent = config.ready ? '百炼已配置' : '百炼未配置'
  $('auto-notice').hidden = !config.autoFill
  $('terms-mode').textContent = config.autoFill ? '自动生成，可手填' : '选填'
  $('test-connection').disabled = !config.ready
  paintStart()
}
let modelListRequest
function paintModelOptions(models, selected) {
  const options = new Map(models.map(model => [model.id, model.name]))
  if (!options.has(selected)) options.set(selected, selected)
  const select = $('suggestion-model')
  select.replaceChildren(...Array.from(options, ([id, name]) => new Option(name === id ? id : name + ' · ' + id, id)))
  select.value = selected
}
function resetModelList() {
  modelListRequest?.abort()
  feedback('model-feedback')
  paintModelOptions([], config.suggestionModel || 'qwen-flash')
}
async function openSettings() {
  const dialog = $('settings')
  if (dialog.open) return
  feedback('settings-feedback')
  $('api-key').value = ''
  $('api-key').placeholder = config.ready ? '已保存，留空则沿用' : 'sk-…'
  $('api-base').value = config.apiBase || ''
  $('auto-fill').checked = Boolean(config.autoFill)
  resetModelList()
  dialog.showModal()
}
function view() {
  const hash = location.hash.slice(1)
  const name = hash === 'tasks' ? 'tasks' : 'workspace'
  const overview = name === 'tasks'
  $('workspace-view').hidden = overview
  document.body.classList.toggle('overview', overview)
  $('task-title').textContent = overview ? '任务列表' : '转写记录'
  drawWaveform()
  for (const link of document.querySelectorAll('nav a')) {
    if (link.dataset.view === name) link.setAttribute('aria-current', 'page')
    else link.removeAttribute('aria-current')
  }
  if (hash === 'settings') void openSettings()
  window.scrollTo(0, 0)
  $('empty-action').hidden = filter === 'all' && !$('search').value.trim() && name === 'workspace'
}
window.addEventListener('hashchange', view)
$('connection').addEventListener('click', openSettings)

// Keyboard shortcuts only navigate or choose local files. Never start a paid
// operation from a global shortcut or an implicit Return in the course field.
$('course').addEventListener('keydown', event => {
  if (event.key === 'Enter' && !event.isComposing) event.preventDefault()
})
document.addEventListener('keydown', event => {
  if (event.isComposing || event.defaultPrevented) return
  const dialog = document.querySelector('dialog[open]')
  if (event.key === 'Escape' && !event.repeat) {
    if (dialog) {
      event.preventDefault()
      dialog.close()
    } else if (document.activeElement === $('search') && $('search').value) {
      event.preventDefault()
      $('search').value = ''
      paintJobs()
    }
    return
  }
  if (!(event.metaKey || event.ctrlKey) || event.altKey) return
  const key = event.key.toLowerCase()
  if (dialog) {
    if (dialog === $('transcript') && key === 'f') {
      event.preventDefault()
      $('find-text').focus()
      $('find-text').select()
    }
    return
  }
  if (!['1', '2', ',', 'o', 'f'].includes(key) || (event.shiftKey && key !== 'o')) return
  event.preventDefault()
  if (event.repeat) return
  if (key === ',') return openSettings()
  if (key === 'f') {
    if (!$('workspace-view').hidden) {
      location.hash = 'tasks'
      view()
    }
    $('search').focus()
    $('search').select()
    return
  }
  location.hash = key === '2' ? 'tasks' : 'workspace'
  view()
  if (key === 'o') {
    const pick = $(event.shiftKey ? 'choose-folder' : 'choose-files')
    pick.focus()
    pick.click()
  } else $(key === '2' ? 'search' : 'choose-files').focus()
})
$('settings').addEventListener('close', () => {
  modelListRequest?.abort()
  $('api-key').value = ''
  if (document.activeElement === document.body) $('connection').focus()
  if (location.hash === '#settings') history.replaceState(null, '', '#workspace')
})
for (const id of ['api-key', 'api-base']) $(id).addEventListener('input', resetModelList)
$('fetch-models').addEventListener('click', async () => {
  const button = $('fetch-models')
  const controller = new AbortController()
  modelListRequest = controller
  button.disabled = true
  feedback('model-feedback', '正在拉取模型列表…')
  try {
    const { models } = await post('models', { apiKey: $('api-key').value, apiBase: $('api-base').value }, controller.signal)
    if (controller.signal.aborted) return
    paintModelOptions(models, $('suggestion-model').value)
    feedback('model-feedback', models.length ? '已获取 ' + models.length + ' 个模型' : '百炼未返回可用于自动填写的模型。')
  } catch (error) {
    if (!controller.signal.aborted) feedback('model-feedback', error.message, true)
  } finally {
    modelListRequest = undefined
    button.disabled = false
  }
})
for (const button of document.querySelectorAll('.close-dialog')) {
  button.addEventListener('click', () => button.closest('dialog').close())
}
$('settings-form').addEventListener('submit', async event => {
  event.preventDefault()
  const button = $('save-settings')
  if (button.disabled) return
  button.disabled = true
  feedback('settings-feedback', '正在保存设置…')
  try {
    const values = Object.fromEntries(new FormData(event.currentTarget))
    values.autoFill = $('auto-fill').checked
    const previous = config
    config = await post('settings', values)
    if (previous.autoFill !== config.autoFill || previous.suggestionModel !== config.suggestionModel ||
        previous.apiBase !== config.apiBase || values.apiKey) {
      cancelSuggestions()
      scheduleSuggestions()
    }
    paintConfig()
    $('api-key').value = ''
    $('api-key').placeholder = '已保存，留空则沿用'
    $('api-base').value = config.apiBase || ''
    feedback('settings-feedback', '设置已保存在本机。可以先测试连接。')
  } catch (error) { feedback('settings-feedback', error.message, true) }
  finally { button.disabled = false }
})
$('test-connection').addEventListener('click', async () => {
  const button = $('test-connection')
  button.disabled = true
  feedback('settings-feedback', '正在验证百炼 Key…')
  try {
    const result = await post('check')
    feedback('settings-feedback', result.message)
  } catch (error) { feedback('settings-feedback', error.message, true) }
  finally { button.disabled = false }
})

let suggestionTimer
let suggestionRequest
let generatedCourse = ''
let generatedTerms = ''

function cancelSuggestions() {
  clearTimeout(suggestionTimer)
  suggestionRequest?.controller.abort()
  suggestionRequest = undefined
  feedback('suggestion-feedback')
}

function termList() {
  return [...new Set($('terms').value.split(/[\n,，、;；]+/).map(word => word.trim()).filter(Boolean))]
}

function suggestionInput() {
  const course = $('course').value.trim()
  const fileName = pending[0]?.file.name
  if (!config.autoFill || termList().length || (!course && !fileName)) return
  return course ? { course } : { fileName }
}

function scheduleSuggestions(delay = 0) {
  if (uploading) return
  const input = suggestionInput()
  if (input && suggestionRequest?.key === JSON.stringify(input)) return
  cancelSuggestions()
  if (input) suggestionTimer = setTimeout(() => { void requestSuggestions() }, delay)
}

function requestSuggestions() {
  clearTimeout(suggestionTimer)
  const input = suggestionInput()
  if (!input) return
  const key = JSON.stringify(input)
  if (suggestionRequest?.key === key) return suggestionRequest.promise
  cancelSuggestions()
  const controller = new AbortController()
  const promise = suggest(input, controller)
  suggestionRequest = { controller, promise, key }
  return promise
}

async function suggest(input, controller) {
  const { course } = input
  feedback('suggestion-feedback', course ? '正在生成专业热词…' : '正在根据文件名填写课程和热词…')
  try {
    const result = await post('suggestions', input, controller.signal)
    if (controller.signal.aborted) return
    if ((!course && !result.course) || !result.terms?.length) {
      feedback('suggestion-feedback', '未生成专业热词。请补充课程名或手动填写热词。', true)
      return
    }
    if (!course) {
      generatedCourse = result.course
      $('course').value = generatedCourse
    }
    if (!termList().length) {
      generatedTerms = result.terms.join('、')
      $('terms').value = generatedTerms
      updateTermCount()
    }
    feedback('suggestion-feedback')
  } catch (error) {
    if (!controller.signal.aborted) feedback('suggestion-feedback', error.message + ' 可手动填写。', true)
  } finally {
    if (suggestionRequest?.controller === controller) suggestionRequest = undefined
  }
}

function clearGeneratedTerms() {
  if ($('terms').value === generatedTerms) $('terms').value = ''
  generatedTerms = ''
  updateTermCount()
}

function firstFileChanged(previous) {
  if (previous === pending[0]) return
  // A filename-derived course belongs to that file even after opting out.
  if (generatedCourse && $('course').value === generatedCourse) {
    $('course').value = ''
    generatedCourse = ''
    clearGeneratedTerms()
  }
  scheduleSuggestions()
}

function courseEdited(event) {
  generatedCourse = ''
  clearGeneratedTerms()
  if (event.isComposing || !$('course').value.trim()) cancelSuggestions()
  else scheduleSuggestions(750)
}
$('course').addEventListener('input', courseEdited)
$('course').addEventListener('compositionend', courseEdited)
$('terms').addEventListener('input', () => {
  generatedTerms = ''
  cancelSuggestions()
  updateTermCount()
})
function updateTermCount() {
  const terms = termList()
  const length = Array.from(terms.join('')).length
  const invalid = terms.length > 40 || length > 350
  $('terms-count').textContent = terms.length + ' / 40 个 · ' + length + ' / 350 字'
  $('terms-count').classList.toggle('problem', invalid)
  $('terms').setAttribute('aria-invalid', String(invalid))
  return !invalid
}

function paintStart() {
  document.body.classList.toggle('has-files', pending.length > 0)
  $('start').disabled = choosing || uploading || !pending.length
  $('choose-files').className = 'button ' + (pending.length ? 'secondary' : 'primary')
  $('draft-count').textContent = pending.length
  $('draft-count').hidden = !pending.length
  if (!uploading) $('start-label').textContent = !config.ready && pending.length ? '先设置百炼连接'
    : pending.length > 1 ? '转写 ' + pending.length + ' 个文件' : '开始转写'
}

function acceptFiles(fileList) {
  if (!fileList.length) return
  const previous = pending[0]
  let skipped = 0
  let duplicates = 0
  for (const file of fileList) {
    if (!mediaExtension.test(file.name) || file.size > 5 * 1024 ** 3 || file.size === 0) { skipped++; continue }
    const identity = [file.path, file.size, file.lastModified].join('|')
    if (pending.some(item => item.identity === identity)) duplicates++
    else pending.push({ file, identity, id: crypto.randomUUID() })
  }
  firstFileChanged(previous)
  if (!config.autoFill && !$('course').value.trim() && pending[0]?.file.webkitRelativePath) {
    $('course').value = pending[0].file.webkitRelativePath.split('/')[0].slice(0, 50)
  }
  const notes = []
  if (skipped) notes.push('已跳过 ' + skipped + ' 个格式不支持、为空或超过 5 GB 的文件。')
  if (duplicates) notes.push(duplicates + ' 个文件已在列表中。')
  feedback('import-feedback', notes.join(' '), Boolean(skipped))
  paintFiles()
}
function paintReviewLink() {
  $('check-records').hidden = !pending.some(item => item.blocked) ||
    !jobs.some(job => job.state === 'uncertain' && !job.canQuery)
}
function paintFiles() {
  $('selected').hidden = !pending.length
  paintReviewLink()
  $('selected-count').textContent = '已选 ' + pending.length + ' 个文件'
  const sum = pending.reduce((size, item) => size + item.file.size, 0)
  if (pending.length > 1) $('selected-count').textContent += ' · ' + bytes(sum)
  const list = document.createDocumentFragment()
  for (const item of pending) {
    const row = element('li')
    const filename = element('span', '', item.file.name)
    filename.title = item.file.name
    const button = element('button', 'icon-button')
    button.type = 'button'
    button.dataset.remove = item.id
    button.disabled = uploading
    button.setAttribute('aria-label', '移除 ' + item.file.name)
    const icon = element('span')
    icon.dataset.icon = 'close'
    button.append(icon)
    row.append(filename, element('small', '', bytes(item.file.size)))
    if (item.blocked) row.classList.add('blocked')
    if (item.warning) {
      const compare = element('button', 'text-button', '单独核查')
      compare.type = 'button'
      compare.dataset.compare = item.id
      compare.setAttribute('aria-haspopup', 'dialog')
      compare.disabled = uploading
      row.append(compare)
    }
    row.append(button)
    list.append(row)
  }
  decorate(list)
  $('selected-list').replaceChildren(list)
  paintStart()
  updateTermCount()
}
$('selected-list').addEventListener('click', event => {
  const compare = event.target.closest('button')?.dataset.compare
  if (compare && !uploading && !choosing) {
    const item = pending.find(item => item.id === compare)
    if (!item?.warning || $('source-check').open) return
    $('source-name').textContent = item.file.name
    $('source-risk').textContent = item.warning
    $('source-check').dataset.item = item.id
    $('source-checked').checked = false
    $('source-send').disabled = true
    $('source-check').showModal()
    return
  }
  const remove = event.target.closest('button')?.dataset.remove
  if (!uploading && remove) {
    const index = pending.findIndex(item => item.id === remove)
    const previous = pending[0]
    pending = pending.filter(item => item.id !== remove)
    firstFileChanged(previous)
    paintFiles()
    if (!pending.some(item => item.blocked)) feedback('import-feedback')
    const buttons = $('selected-list').querySelectorAll('[data-remove]')
    const next = buttons[Math.min(index, buttons.length - 1)] || $('choose-files')
    next.focus()
  }
})
$('clear-files').addEventListener('click', () => {
  if (uploading) return
  const previous = pending[0]
  pending = []
  firstFileChanged(previous)
  paintFiles()
  feedback('import-feedback')
  $('choose-files').focus()
})
async function chooseFiles(method, value) {
  if (uploading || choosing) return
  const focused = document.activeElement
  choosing = true
  $('choose-files').disabled = $('choose-folder').disabled = $('start').disabled = true
  try { acceptFiles(await window.mygo.call(method, value)) }
  catch (error) { feedback('import-feedback', error.message, true) }
  finally {
    choosing = false
    $('choose-files').disabled = $('choose-folder').disabled = false
    paintStart()
    if (document.activeElement === document.body && focused !== document.body) focused.focus({ preventScroll: true })
  }
}
for (const [button, folder] of [['choose-files', false], ['choose-folder', true]]) {
  $(button).addEventListener('click', () => chooseFiles('Desktop.Select', folder))
}
const drop = $('drop-zone')
let dragDepth = 0
drop.addEventListener('dragenter', event => { event.preventDefault(); if (!uploading) { dragDepth++; drop.classList.add('drag') } })
drop.addEventListener('dragover', event => event.preventDefault())
drop.addEventListener('dragleave', () => { if (--dragDepth <= 0) { dragDepth = 0; drop.classList.remove('drag') } })
drop.addEventListener('drop', event => {
  event.preventDefault()
  dragDepth = 0
  drop.classList.remove('drag')
})
for (const type of ['dragover', 'drop']) {
  document.addEventListener(type, event => {
    if (event.dataTransfer.types.includes('Files')) event.preventDefault()
  })
}
window.mygo.on('mygo:file-drop', async ({ paths, x, y }) => {
  dragDepth = 0
  drop.classList.remove('drag')
  if (uploading || document.querySelector('dialog[open]') || !drop.contains(document.elementFromPoint(x, y))) return
  await chooseFiles('Desktop.Dropped', paths)
})
$('source-checked').addEventListener('change', event => {
  $('source-send').disabled = !event.target.checked
})
$('source-send').addEventListener('click', () => {
  const dialog = $('source-check')
  if (!dialog.open || !$('source-checked').checked || uploading || choosing) return
  const item = pending.find(item => item.id === dialog.dataset.item)
  dialog.close()
  if (item?.previous) void importFiles(item)
})
$('options').addEventListener('submit', async event => {
  event.preventDefault()
  if (!$('source-check').open) await importFiles()
})
function lockImport(busy) {
  uploading = busy
  for (const id of ['start', 'choose-files', 'choose-folder', 'clear-files', 'course', 'terms']) $(id).disabled = busy
  paintFiles()
}

async function importFiles(confirmed) {
  if (uploading || choosing) return
  if (!pending.length) return feedback('import-feedback', '请先选择课程视频或音频。', true)
  if (!config.ready) {
    feedback('import-feedback', '请先填写百炼 API Key。', true)
    return openSettings()
  }
  // Flush the debounce or join the existing request before capturing the
  // batch. A second click must not create another paid request.
  if (suggestionInput()) {
    const connection = config
    lockImport(true)
    $('start-label').textContent = '等待专业热词…'
    try {
      await requestSuggestions()
    } finally {
      lockImport(false)
    }
    if (connection !== config) {
      return feedback('import-feedback', '连接设置已更新，请核对热词后重新开始。', true)
    }
  }
  if (config.autoFill && !termList().length) {
    $('terms').focus()
    return feedback('import-feedback', '未取得热词，尚未提交。可手动填写、点击开始重试，或在连接设置中关闭自动填写。', true)
  }
  const params = { course: $('course').value, terms: $('terms').value }
  if (!updateTermCount()) {
    $('terms').focus()
    return feedback('import-feedback', '请将热词限制在 40 个、共 350 字以内。', true)
  }
  const files = confirmed ? [confirmed] : [...pending]
  const total = files.length
  const failures = []
  cancelSuggestions()
  lockImport(true)
  const progress = $('upload-progress')
  progress.hidden = false
  progress.max = total
  progress.value = 0
  feedback('import-feedback', '正在将文件交给本机处理…')
  try {
    for (const [index, item] of files.entries()) {
      $('start-label').textContent = '导入 ' + (index + 1) + ' / ' + total
      try {
        const args = [item.file.path, item.id, params.course, params.terms]
        const result = confirmed
          ? await window.mygo.call('Desktop.ConfirmSource', ...args, item.previous)
          : await window.mygo.call('Desktop.Enqueue', ...args)
        item.blocked = Boolean(result.warning)
        item.warning = result.warning
        item.previous = result.previous
        if (item.warning) {
          failures.push(item.file.name + '：' + item.warning + '请在文件列表中单独核查。')
          continue
        }
        if (result.id !== item.id) throw new Error('未确认入队，请查看转写记录。')
        pending = pending.filter(candidate => candidate.id !== item.id)
        paintFiles()
        void refresh()
      } catch (error) {
        item.blocked = true
        item.warning = item.previous = undefined
        failures.push(item.file.name + '：' + error.message)
      } finally { progress.value = index + 1 }
    }
  } finally {
    if (!pending.length && generatedCourse && $('course').value === generatedCourse) {
      $('course').value = ''
      generatedCourse = ''
      clearGeneratedTerms()
    }
    progress.hidden = true
    lockImport(false)
    const added = total - failures.length
    feedback('import-feedback', failures.length
      ? '已加入队列 ' + added + ' 个。' + failures.length + ' 个文件未导入，仍在列表中。' + failures[0]
      : pending.length ? '已提交当前文件，其余文件仍在列表中。' : '', Boolean(failures.length))
    if (added) {
      filter = 'all'
      $('search').value = ''
      $('task-table').scrollTop = 0
      paintJobs()
    }
    if (failures.length && !$('workspace-view').hidden && !document.querySelector('dialog[open]')) {
      const target = $('check-records').hidden ? $('import-feedback') : $('check-records')
      target.focus()
      target.scrollIntoView({ block: 'nearest' })
    }
    if (!pending.length && !$('workspace-view').hidden && !document.querySelector('dialog[open]')) {
      location.hash = 'tasks'
      view()
      $('task-title').focus({ preventScroll: true })
      queueFeedback('已将 ' + added + ' 个文件加入队列。完成后可查看文稿。')
    }
    await refresh()
  }
}

function transcriptionProgress(state) {
  const current = transcriptionStages.indexOf(state)
  const label = states[state]
  const group = element('div', 'job-progress')
  const track = element('div', 'job-progress-track')
  track.setAttribute('role', 'progressbar')
  track.setAttribute('aria-label', '转写进度')
  track.setAttribute('aria-valuemin', '0')
  track.setAttribute('aria-valuemax', String(transcriptionStages.length))
  track.setAttribute('aria-valuenow', String(Math.max(0, current)))
  track.setAttribute('aria-valuetext', label)
  for (const index of transcriptionStages.keys()) {
    const part = element('span', index < current ? 'complete' : index === current ? 'current' : '')
    track.append(part)
  }
  group.append(track, element('small', 'job-progress-stage', current < 0 ? label : (current + 1) + '/' + transcriptionStages.length + ' · ' + label))
  return group
}

function jobGroup(job) {
  if (job.state === 'closed') return 'canceled'
  if (active.has(job.state)) return 'active'
  if (job.editing?.error && !job.editing.running) return 'failed'
  if (job.state === 'done' || job.state === 'canceled') return job.state
  return 'failed'
}

function visibleJobs() {
  const search = $('search').value.trim().toLocaleLowerCase()
  return jobs.filter(job => {
    return (filter === 'all' || filter === jobGroup(job)) && (job.name + ' ' + job.course).toLocaleLowerCase().includes(search)
  })
}

// Use the original selection order, including filtered rows. Two recordings
// may have the same filename, course, and even the same short ID.
function showSkipped(target, skipped, selection) {
  if (!skipped?.length) return
  const counts = new Map()
  const positions = new Map()
  selection.forEach(({ id, name }, index) => {
    counts.set(name, (counts.get(name) || 0) + 1)
    positions.set(id, index + 1)
  })
  const list = element('span', 'skip-list')
  for (const { id, name, reason } of skipped) {
    const position = counts.get(name) > 1 ? '（所选第 ' + positions.get(id) + ' 项）' : ''
    const row = element('span', 'skip-item')
    row.append(element('strong', '', name + position), ' · ' + reason)
    list.append(row)
  }
  // The completed export's actual skips take precedence over the preview.
  if (target === $('batch-hint') && $('records-feedback').querySelector('.skip-list')?.textContent === list.textContent) return
  target.append(list)
  target.tabIndex = 0
}

function paintBatchBar(visible = visibleJobs()) {
  const selectable = visible.filter(job => job.state === 'done')
  const checkedVisible = selectable.filter(job => selectedJobs.has(job.id)).length
  const selectAll = $('select-all')
  selectAll.disabled = selectable.length === 0
  selectAll.checked = selectable.length > 0 && checkedVisible === selectable.length
  selectAll.indeterminate = checkedVisible > 0 && checkedVisible < selectable.length

  const selected = jobs.filter(job => job.state === 'done' && selectedJobs.has(job.id))
  $('batch-bar').hidden = selected.length === 0
  const outside = selected.length - checkedVisible
  $('batch-count').textContent = '已选 ' + selected.length + ' 项' + (outside ? '（含筛选外 ' + outside + ' 项）' : '')
  const needCorrect = selected.filter(job => !job.missingText && !job.editing?.done && !job.editing?.running).length
  $('batch-correct').textContent = needCorrect ? '纠错 ' + needCorrect + ' 篇（计费）' : '批量纠错'
  $('batch-correct').disabled = batchBusy || needCorrect === 0
  const format = $('batch-format').value
  const skipped = []
  const eligible = selected.filter(job => {
    let reason
    if (job.missingText || (format === 'srt' && !job.subtitles)) {
      reason = job.subtitleIssue || '没有可用的字幕时间'
    } else if (format !== 'srt' && job.editing?.running && (job.editing.correction || job.editing.rerunning)) {
      reason = '纠错进行中，完成后可导出 Markdown 或 TXT'
    }
    if (reason) skipped.push({ id: job.id, name: job.name, reason })
    return !reason
  })
  const corrected = eligible.filter(job => job.editing?.done && job.editing.correction).length
  const detail = format === 'srt' ? 'SRT · 原始字幕'
    : (format === 'md' ? 'Markdown' : 'TXT') + ' · 纠错稿 ' + corrected + ' 篇，原稿 ' + (eligible.length - corrected) + ' 篇'
  const hint = $('batch-hint')
  hint.removeAttribute('tabindex')
  hint.textContent = detail + (skipped.length ? ' · 将跳过 ' + skipped.length + (format === 'srt' ? ' 篇无字幕文稿' : ' 篇文稿') : '')
  showSkipped(hint, skipped, selected)
  $('batch-export').disabled = batchBusy || !eligible.length
  $('batch-format').disabled = batchBusy
  $('batch-clear').disabled = batchBusy
}
$('batch-format').addEventListener('change', () => {
  if ($('records-feedback').querySelector('.skip-list')) feedback('records-feedback')
  paintBatchBar()
})

function paintJobs() {
  const focused = $('jobs').contains(document.activeElement) ? document.activeElement.dataset : null
  const validDone = new Set(jobs.filter(job => job.state === 'done').map(job => job.id))
  for (const id of Array.from(selectedJobs)) {
    if (!validDone.has(id)) selectedJobs.delete(id)
  }
  const counts = { all: jobs.length, active: 0, done: 0, failed: 0, canceled: 0 }
  for (const job of jobs) counts[jobGroup(job)]++
  if (!counts.active && $('records-feedback').dataset.transient) feedback('records-feedback')
  paintReviewLink()
  $('nav-count').hidden = !counts.active
  $('nav-count').textContent = counts.active
  document.body.classList.toggle('has-jobs', counts.all > 0)
  const summary = []
  if (counts.active) summary.push(counts.active + ' 项处理中')
  if (counts.failed) summary.push(counts.failed + ' 项待处理')
  if (counts.done) summary.push(counts.done + ' 项已完成')
  if (counts.canceled) summary.push(counts.canceled + ' 项已停止')
  $('queue-summary').textContent = summary.join('　·　') || '还没有转写任务'
  $('record-summary').textContent = counts.all ? '共 ' + counts.all + ' 项' : ''
  for (const button of $('filters').querySelectorAll('button')) {
    const key = button.dataset.filter
    button.hidden = key === 'canceled' && !counts.canceled && filter !== key
    button.textContent = { all: '全部', active: '处理中', done: '已完成', failed: '待处理', canceled: '已停止' }[key] + (counts[key] ? ' ' + counts[key] : '')
    button.setAttribute('aria-pressed', String(key === filter))
  }
  const visible = visibleJobs()
  $('empty').hidden = Boolean(visible.length)
  $('task-table').hidden = !visible.length
  const filtering = filter !== 'all' || Boolean($('search').value.trim())
  $('empty-title').textContent = filtering ? '没有匹配的记录' : '还没有转写记录'
  $('empty-copy').textContent = filtering ? '试试其他课程名、文件名或筛选条件。' : '导入后可在这里查看进度、核对文稿和批量导出。'
  $('empty-action').hidden = !filtering && !$('workspace-view').hidden
  $('empty-action').textContent = filtering ? '清除筛选' : '导入课程'
  const fragment = document.createDocumentFragment()
  let restoreFocus
  for (const job of visible) {
    const row = element('tr')
    const selectCell = element('td', 'select-col')
    const checkbox = element('input')
    checkbox.type = 'checkbox'
    checkbox.dataset.select = job.id
    checkbox.setAttribute('aria-label', '选择 ' + job.name)
    if (job.state === 'done') {
      checkbox.checked = selectedJobs.has(job.id)
      if (checkbox.checked) row.classList.add('is-selected')
    } else {
      checkbox.disabled = true
      checkbox.title = '转写完成后可选择'
    }
    selectCell.append(checkbox)
    if (focused?.select === job.id) restoreFocus = checkbox
    const name = element('td')
    const title = element('div', 'job-name', job.name)
    const meta = element('div', 'job-sub', job.course + ' · ' + bytes(job.size))
    if (job.duration > 0) meta.append(element('span', 'compact-duration', ' · ' + duration(job.duration)))
    name.append(title, meta)
    const unconfirmed = job.state === 'uncertain' && !job.canQuery
    const note = unconfirmed ? '未收到任务编号，可能已计费。再次导入前请先核查。'
      : job.missingText ? job.subtitleIssue : job.message
    if (note) name.append(element('div', 'job-sub job-note', note))
    if (job.editing?.error && !job.editing.running) name.append(element('div', 'job-sub job-note', job.editing.error))
    const status = element('td')
    if (active.has(job.state)) {
      status.append(transcriptionProgress(job.state))
    } else if (job.state === 'done' && job.editing?.running) {
      const progress = job.editing.totalBatches ? ' ' + job.editing.completedBatches + '/' + job.editing.totalBatches : ''
      status.append(element('span', 'status correcting', '纠错中' + progress))
    } else if (job.editing?.error) {
      status.append(element('span', 'status failed', job.editing.done ? '重新纠错失败' : '纠错中断'))
    } else if (job.state === 'done' && job.editing?.done) {
      status.append(element('span', 'status done', job.editing.correction ? '已纠错' : '使用原文'))
    } else {
      const state = job.state === 'uncertain' && job.canQuery ? '查询中断' : states[job.state]
      status.append(element('span', 'status ' + job.state, state || job.state))
    }
    const action = element('td', 'job-actions')
    const label = job.state === 'done' ? '查看文稿' : job.state === 'uncertain' && job.canQuery ? '查询原任务' : job.state === 'failed' && job.retryable && !job.canQuery ? '重试' : ''
    if (label && !job.missingText) {
      const button = element('button', 'text-button', label)
      button.type = 'button'
      button.dataset.job = job.id
      button.dataset.action = job.state === 'done' ? 'open' : 'retry'
      action.append(button)
    }
    if (unconfirmed) {
      const review = element('button', 'text-button', '如何核查')
      review.type = 'button'
      review.dataset.job = job.id
      review.dataset.action = 'review'
      review.setAttribute('aria-haspopup', 'dialog')
      action.append(review)
    } else if (job.state === 'submitting') {
      action.append(element('span', 'job-sub', '等待编号'))
    } else if (active.has(job.state) || job.state === 'uncertain') {
      const cancel = element('button', 'text-button', '取消')
      cancel.type = 'button'
      cancel.dataset.job = job.id
      cancel.dataset.action = 'cancel'
      action.append(cancel)
    }
    if (pendingActions.has(job.id)) for (const control of action.children) control.disabled = true
    if (!action.childElementCount) action.append(document.createTextNode('—'))
    if (focused?.job === job.id) restoreFocus = Array.from(action.children).find(button => button.dataset.action === focused.action)
    for (const button of action.querySelectorAll('button')) {
      button.setAttribute('aria-label', button.textContent + ' · ' + job.name)
    }
    row.append(selectCell, name, element('td', '', job.duration > 0 ? duration(job.duration) : '—'), status, action)
    fragment.append(row)
  }
  $('jobs').replaceChildren(fragment)
  paintBatchBar(visible)
  if (focused) {
    const next = restoreFocus || $('search')
    next.focus({ preventScroll: true })
    if (next.matches(':focus-visible')) next.scrollIntoView({ block: 'nearest' })
  }
}
$('empty-action').addEventListener('click', () => {
  if (filter !== 'all' || $('search').value.trim()) {
    filter = 'all'
    $('search').value = ''
    paintJobs()
    $('search').focus()
  } else {
    location.hash = 'workspace'
    view()
    $('choose-files').focus()
  }
})
$('check-records').addEventListener('click', () => {
  location.hash = 'tasks'
  view()
  $('search').value = ''
  filter = 'failed'
  paintJobs()
  $('task-table').scrollTop = 0
  const target = $('jobs').querySelector('[data-action=review]') || $('task-title')
  target.focus()
  target.scrollIntoView({ block: 'nearest' })
})
$('filters').addEventListener('click', event => {
  const key = event.target.closest('button')?.dataset.filter
  if (key) { filter = key; paintJobs(); $('task-table').scrollTop = 0 }
})
$('search').addEventListener('input', () => {
  paintJobs()
  $('task-table').scrollTop = 0
})
$('select-all').addEventListener('change', event => {
  const checked = event.target.checked
  for (const job of visibleJobs()) {
    if (job.state !== 'done') continue
    if (checked) selectedJobs.add(job.id)
    else selectedJobs.delete(job.id)
  }
  lastSelectedId = undefined
  paintJobs()
})
$('batch-clear').addEventListener('click', () => {
  const restoreFocus = document.activeElement === $('batch-clear')
  selectedJobs.clear()
  lastSelectedId = undefined
  feedback('records-feedback')
  paintJobs()
  if (restoreFocus) ($('select-all').disabled || $('task-table').hidden ? $('search') : $('select-all')).focus()
})
$('batch-correct').addEventListener('click', async () => {
  const ids = jobs.filter(job => job.state === 'done' && selectedJobs.has(job.id)).map(job => job.id)
  if (!ids.length || batchBusy) return
  batchBusy = true
  paintBatchBar()
  feedback('records-feedback', '正在启动批量纠错…')
  try {
    const result = await post('jobs/editing', { ids })
    if (result.started > 0) {
      const notes = ['已开始纠错 ' + result.started + ' 篇文稿。']
      if (result.alreadyDone) notes.push('跳过 ' + result.alreadyDone + ' 篇已纠错')
      if (result.alreadyRunning) notes.push('跳过 ' + result.alreadyRunning + ' 篇纠错中')
      feedback('records-feedback', notes.join(' '))
    } else {
      feedback('records-feedback', result.skipped ? result.skipped + ' 篇文稿没有可纠错的片段。' : '所选文稿均已纠错或正在纠错中。')
    }
    await refresh()
  } catch (error) {
    feedback('records-feedback', error.message, true)
  } finally {
    batchBusy = false
    paintBatchBar()
  }
})
$('batch-export').addEventListener('click', async () => {
  const selection = jobs.filter(job => job.state === 'done' && selectedJobs.has(job.id))
  const ids = selection.map(job => job.id)
  if (!ids.length || batchBusy) return
  const format = $('batch-format').value
  const focused = document.activeElement === $('batch-export')
  batchBusy = true
  paintBatchBar()
  feedback('records-feedback')
  try {
    const result = await window.mygo.call('Desktop.ExportBatch', ids, format)
    if (!result?.canceled) {
      const notes = ['已导出 ' + result.exported + ' 篇文稿。']
      if (result.renamed) notes.push(result.renamed + ' 份文件已另存，原文件保留。')
      if (result.skippedRunning) notes.push('跳过 ' + result.skippedRunning + ' 篇正在纠错的文稿')
      if (result.skippedNoSubtitles) notes.push('跳过 ' + result.skippedNoSubtitles + ' 篇无字幕文稿')
      const otherSkips = result.skipped.length - result.skippedRunning - result.skippedNoSubtitles
      if (otherSkips) notes.push('另有 ' + otherSkips + ' 篇无法导出')
      feedback('records-feedback', notes.join(' '))
      showSkipped($('records-feedback'), result.skipped, selection)
    }
  } catch (error) {
    feedback('records-feedback', error.message, true)
  } finally {
    batchBusy = false
    paintBatchBar()
    if (focused && document.activeElement === document.body) $('batch-export').focus({ preventScroll: true })
  }
})
function showSubmission(job) {
  const dialog = $('submission')
  if (dialog.open) return
  dialog.dataset.job = job.id
  $('submission-file').textContent = job.name + ' · ' + duration(job.duration)
  $('submission-time').textContent = job.submittedAt ? '本机提交时间 ' + new Date(job.submittedAt).toLocaleString() : '旧记录未保存提交时间'
  $('submission-checked').checked = false
  $('submission-release').disabled = true
  feedback('submission-error')
  dialog.showModal()
}
$('submission-checked').addEventListener('change', event => {
  $('submission-release').disabled = !event.target.checked
})
$('submission-release').addEventListener('click', async () => {
  const dialog = $('submission')
  const id = dialog.dataset.job
  if (!dialog.open || !$('submission-checked').checked || pendingActions.has(id)) return
  pendingActions.add(id)
  $('submission-release').disabled = true
  try {
    await post('jobs/' + id + '/reviewed')
    if (dialog.dataset.job === id) dialog.close()
    feedback('records-feedback', '已结束本地跟踪，没有重新提交。再次导入可能再次计费。')
  } catch (error) {
    if (dialog.dataset.job === id) {
      feedback('submission-error', error.message, true)
      $('submission-release').disabled = !$('submission-checked').checked
    }
  } finally {
    pendingActions.delete(id)
    await refresh()
    paintJobs()
  }
})
$('submission').addEventListener('close', () => {
  if (!$('submission').open && (document.activeElement === document.body || $('submission').contains(document.activeElement))) {
    const opener = Array.from($('jobs').querySelectorAll('[data-action=review]')).find(b => b.dataset.job === $('submission').dataset.job)
    const next = opener || $('search')
    next.focus({ preventScroll: true })
  }
})
$('jobs').addEventListener('click', async event => {
  const checkbox = event.target.closest('input[data-select]')
  if (checkbox) {
    const id = checkbox.dataset.select
    const checked = checkbox.checked
    const selectable = visibleJobs().filter(job => job.state === 'done').map(job => job.id)
    if (event.shiftKey && lastSelectedId && selectable.includes(lastSelectedId) && selectable.includes(id)) {
      const from = selectable.indexOf(lastSelectedId)
      const to = selectable.indexOf(id)
      const [start, end] = from < to ? [from, to] : [to, from]
      for (let i = start; i <= end; i++) {
        if (checked) selectedJobs.add(selectable[i])
        else selectedJobs.delete(selectable[i])
      }
    } else if (checked) {
      selectedJobs.add(id)
    } else {
      selectedJobs.delete(id)
    }
    lastSelectedId = id
    paintJobs()
    return
  }
  const button = event.target.closest('button')
  if (!button) return
  const job = jobs.find(item => item.id === button.dataset.job)
  if (!job || pendingActions.has(job.id)) return
  if (button.dataset.action === 'review') return showSubmission(job)
  if (button.dataset.action === 'open') return showTranscript(job)
  pendingActions.add(job.id)
  for (const control of button.parentElement.children) control.disabled = true
  feedback('records-feedback')
  try {
    await post('jobs/' + job.id + '/' + button.dataset.action)
    if (button.dataset.action === 'retry') {
      queueFeedback(job.canQuery ? '正在查询原任务，不会重新提交。' : '已重新加入转写队列。')
      if (filter === 'failed') filter = 'all'
    }
  }
  catch (error) { feedback('records-feedback', error.message, true) }
  finally {
    pendingActions.delete(job.id)
    await refresh()
    paintJobs()
  }
})
let transcriptView
let transcriptTimer
function paintCorrectionProgress(view, editing) {
  const panel = $('correction-progress')
  panel.hidden = !(editing.running || (editing.done && editing.correction))
  if (panel.hidden) return
  const total = editing.totalBatches
  const completed = editing.completedBatches
  const bar = $('correction-bar')
  const state = $('correction-progress-state')
  const count = view.changes || 0
  const label = editing.done
    ? '纠错完成 · ' + (count ? count + ' 句有改动，可展开核对原句' : '未改动正文')
    : total ? '正在纠错 · 已完成 ' + completed + '/' + total + ' 批' : '正在纠错…'
  if (state.textContent !== label) state.textContent = label
  if (!editing.done && !completed) {
    bar.removeAttribute('value')
    $('correction-percent').textContent = ''
    return
  }
  const percent = editing.done ? 100 : Math.min(99, Math.floor(completed * 100 / Math.max(total, 1)))
  bar.value = percent
  $('correction-percent').textContent = percent + '%'
}

function paintTranscriptEditing(view, editing) {
  if (transcriptView !== view) return
  const activeControl = $('transcript-editing').contains(document.activeElement) ? document.activeElement : null
  view.editing = editing
  const resume = !editing.running && !editing.done && (editing.error || editing.completedBatches > 0)
  $('correction-toggle').hidden = Boolean(resume)
  $('resume-correction').hidden = !resume
  $('resume-correction').disabled = view.busy
  $('restore-correction').hidden = !editing.restoreAvailable
  $('restore-correction').disabled = view.busy
  $('correction-label').textContent = editing.done ? '使用纠错稿' : editing.running ? '应用纠错结果' : '文稿纠错（计费）'
  $('correct-terms').checked = editing.correction
  $('correct-terms').disabled = view.busy || editing.rerunning
  $('rerun-correction').hidden = !editing.rerunAvailable
  $('rerun-correction').disabled = view.busy
  $('cancel-correction').hidden = !editing.running
  $('cancel-correction').disabled = view.busy
  $('transcript-editing').hidden = false
  paintExportOptions(view)
  paintCorrectionProgress(view, editing)
  feedback('transcript-feedback', editing.error, Boolean(editing.error))
  if (activeControl?.closest('[hidden]') && !view.busy) {
    const control = resume ? $('resume-correction') : $('correct-terms')
    control.focus({ preventScroll: true })
  }
}

function paintExportOptions(view) {
  const { running, correction, rerunning } = view.editing
  $('previous-doc').disabled = Boolean(view.busy || view.exporting || view.index <= 0)
  $('next-doc').disabled = Boolean(view.busy || view.exporting || view.index >= view.documents.length - 1)
  const blocked = running && (correction || rerunning)
  for (const button of $('download-links').children) {
    button.disabled = Boolean(view.exporting || (button.dataset.format !== 'srt' && (blocked || view.busy)))
  }
  const original = view.subtitles && (blocked || correction) ? '，SRT 导出原文' : ''
  const hint = blocked ? '纠错完成后可导出 Markdown 和 TXT' : correction ? 'Markdown 和 TXT 导出纠错稿' : '导出原始转写'
  const issue = view.subtitleIssue ? '。无法导出 SRT，' + view.subtitleIssue : ''
  const message = view.exportError || view.exportStatus || hint + original + issue
  if ($('export-hint').textContent !== message) $('export-hint').textContent = message
  $('export-hint').classList.toggle('problem', Boolean(view.exportError))
}

// WebKit drops focus when a busy control is disabled. Respect any move
// the user made while waiting for the desktop operation to finish.
function restoreTranscriptFocus(control) {
  if (!control || document.activeElement !== document.body) return
  const next = control.disabled || control.closest('[hidden]')
    ? ($('resume-correction').hidden ? $('correct-terms') : $('resume-correction')) : control
  next.focus({ preventScroll: true })
}

async function renderTranscript(view) {
  const revision = view.revision
  const result = await api(view.path + '/result?view=1')
  if (transcriptView !== view || revision !== view.revision) return
  const fragment = document.createDocumentFragment()
  view.changes = 0
  view.nextChange = 0
  for (const [index, segment] of result.segments.entries()) {
    if (!segment.text) continue
    const p = element('p')
    const time = Number.isFinite(segment.start_time) ? duration(segment.start_time / 1000) : '—'
    p.append(element('time', '', time), element('span', '', segment.text))
    const original = result.originals?.[index]
    if (original && result.editing.correction) {
      view.changes++
      const source = element('div', 'original-line', original)
      highlightChange(p.lastChild, source)
      const review = element('div', 'review-line')
      const details = element('details')
      details.append(element('summary', '', '核对原句'), source)
      review.append(p, details)
      fragment.append(review)
    } else fragment.append(p)
  }
  if (!fragment.childElementCount) fragment.append(element('p', '', result.text || '没有可显示的正文。'))
  $('transcript-body').replaceChildren(fragment)
  $('only-changes').hidden = $('next-change').hidden = !view.changes
  $('only-changes').setAttribute('aria-pressed', 'false')
  findText()
  paintTranscriptEditing(view, result.editing)
}

// Compare Unicode code points so the highlight never splits a surrogate pair.
function highlightChange(span, source) {
  const old = Array.from(source.textContent)
  const current = Array.from(span.textContent)
  let start = 0
  let end = current.length
  let oldEnd = old.length
  while (start < end && current[start] === old[start]) start++
  while (end > start && oldEnd > start && current[end - 1] === old[oldEnd - 1]) {
    end--
    oldEnd--
  }
  if (start < oldEnd) source.replaceChildren(old.slice(0, start).join(''),
    element('del', '', old.slice(start, oldEnd).join('')), old.slice(oldEnd).join(''))
  if (start === end) return
  span.replaceChildren(current.slice(0, start).join(''),
    element('mark', '', current.slice(start, end).join('')), current.slice(end).join(''))
}

// Filtering and finding operate only on the rendered document. The selected
// export version and full transcript sent to Desktop.Export stay unchanged.
$('only-changes').addEventListener('click', () => {
  const view = transcriptView
  if (!view?.changes) return
  const button = $('only-changes')
  const filtered = button.getAttribute('aria-pressed') !== 'true'
  const body = $('transcript-body')
  if (filtered) view.readingPosition = body.scrollTop
  button.setAttribute('aria-pressed', String(filtered))
  for (const line of body.children) {
    const details = line.querySelector('details')
    if (details) {
      if (filtered) {
        details.dataset.expanded = String(details.open)
        details.open = true
      } else details.open = details.dataset.expanded === 'true'
    } else line.hidden = filtered
  }
  body.scrollTop = filtered ? 0 : view.readingPosition
  view.nextChange = 0
  findText()
})

function findText() {
  const view = transcriptView
  if (!view) return
  const query = $('find-text').value.trim().toLocaleLowerCase()
  view.matches = []
  view.match = -1
  $('transcript-body').querySelector('.found')?.classList.remove('found')
  if (query) {
    for (const line of $('transcript-body').children) {
      if (line.hidden) continue
      const text = line.querySelector('p') || line
      if (text.textContent.toLocaleLowerCase().includes(query)) view.matches.push(line)
    }
  }
  $('find-count').textContent = query ? '0 句' : ''
  $('find-next').disabled = !view.matches.length
  moveMatch(1)
}
function moveMatch(direction) {
  const view = transcriptView
  if (!view?.matches?.length) return
  const size = view.matches.length
  view.matches[view.match]?.classList.remove('found')
  view.match = (view.match + direction + size) % size
  const line = view.matches[view.match]
  line.classList.add('found')
  line.scrollIntoView({ block: 'center' })
  $('find-count').textContent = (view.match + 1) + '/' + size
}
$('find-text').addEventListener('input', findText)
$('find-next').addEventListener('click', () => moveMatch(1))
$('find-text').addEventListener('keydown', event => {
  if (event.key === 'Enter' && !event.isComposing) {
    event.preventDefault()
    moveMatch(event.shiftKey ? -1 : 1)
  }
})

$('next-change').addEventListener('click', () => {
  const view = transcriptView
  const changes = $('transcript-body').querySelectorAll('.review-line')
  if (!view || !changes.length) return
  const line = changes[view.nextChange]
  view.nextChange = (view.nextChange + 1) % changes.length
  $('transcript-body').querySelector('.current-change')?.classList.remove('current-change')
  line.classList.add('current-change')
  line.querySelector('details').open = true
  line.scrollIntoView({ block: 'center' })
})

function pollTranscript(view) {
  clearTimeout(transcriptTimer)
  if (transcriptView !== view || !view.editing?.running || view.busy) return
  transcriptTimer = setTimeout(async () => {
    if (transcriptView !== view || view.busy) return
    const revision = view.revision
    try {
      const editing = await api(view.path + '/editing')
      if (transcriptView !== view || revision !== view.revision) return
      if (editing.running) paintTranscriptEditing(view, editing)
      else await renderTranscript(view)
    } catch (error) {
      if (transcriptView === view) feedback('transcript-feedback', error.message, true)
    }
    pollTranscript(view)
  }, 1500)
}

async function changeTranscriptEditing(values) {
  const view = transcriptView
  if (!view || view.busy) return
  const focused = $('transcript-editing').contains(document.activeElement) ? document.activeElement : null
  view.exportStatus = ''
  view.exportError = ''
  view.busy = true
  view.revision++
  clearTimeout(transcriptTimer)
  $('correct-terms').disabled = $('rerun-correction').disabled = $('cancel-correction').disabled = true
  $('resume-correction').disabled = $('restore-correction').disabled = true
  paintExportOptions(view)
  let errorMessage
  try {
    const editing = await post(view.path + '/editing', values)
    if (transcriptView === view) {
      paintTranscriptEditing(view, editing)
      await renderTranscript(view)
    }
  } catch (error) {
    errorMessage = error.message
  } finally {
    view.busy = false
    if (transcriptView === view) {
      paintTranscriptEditing(view, view.editing)
      if (errorMessage) feedback('transcript-feedback', errorMessage, true)
      restoreTranscriptFocus(focused)
      pollTranscript(view)
    }
  }
}
$('correct-terms').addEventListener('change', event => { void changeTranscriptEditing({ correction: event.target.checked }) })
$('resume-correction').addEventListener('click', () => { void changeTranscriptEditing({ correction: true }) })
$('restore-correction').addEventListener('click', () => { void changeTranscriptEditing({ restore: true }) })
$('rerun-correction').addEventListener('click', () => { void changeTranscriptEditing({ rerun: true }) })
$('cancel-correction').addEventListener('click', () => { void changeTranscriptEditing({ cancel: true }) })
$('transcript').addEventListener('close', () => {
  if ($('transcript').open) return
  clearTimeout(transcriptTimer)
  // A background refresh may have replaced the button that opened this dialog.
  if (transcriptView && (document.activeElement === document.body || $('transcript').contains(document.activeElement) || document.activeElement.dataset.action === 'open')) {
    const opener = Array.from($('jobs').querySelectorAll('[data-action=open]')).find(button => button.dataset.job === transcriptView.id)
    const next = opener || $('search')
    next.focus({ preventScroll: true })
    next.scrollIntoView({ block: 'nearest' })
  }
  transcriptView = undefined
})

// Keep the reading order stable when background updates change a filter.
for (const [id, offset] of [['previous-doc', -1], ['next-doc', 1]]) {
  $(id).addEventListener('click', () => {
    const view = transcriptView
    if (!view || view.busy || view.exporting) return
    const next = view.documents[view.index + offset]
    if (next) void showTranscript(next, view.documents)
  })
}

async function showTranscript(job, documents = visibleJobs().filter(item => item.state === 'done' && !item.missingText)) {
  clearTimeout(transcriptTimer)
  const index = documents.indexOf(job)
  const view = { id: job.id, path: 'jobs/' + job.id, revision: 0, subtitles: job.subtitles, subtitleIssue: job.subtitleIssue, documents, index }
  $('previous-doc').disabled = index <= 0
  $('next-doc').disabled = index >= documents.length - 1
  $('find-text').value = ''
  $('find-count').textContent = ''
  $('find-next').disabled = true
  transcriptView = view
  $('transcript-title').textContent = job.name
  $('transcript-title').title = job.name
  $('transcript-course').title = job.course
  $('transcript-course').textContent = job.course + ' · ' + duration(job.duration)
  $('transcript-body').replaceChildren(element('p', '', '正在读取文稿…'))
  $('download-links').replaceChildren()
  $('export-hint').textContent = ''
  $('transcript-body').scrollTop = 0
  $('transcript-editing').hidden = true
  if (!$('transcript').open) $('transcript').showModal()
  else $('transcript-body').focus()
  try {
    await renderTranscript(view)
    if (transcriptView !== view) return
    for (const [format, label] of [['md', 'Markdown'], ['txt', 'TXT'], ['srt', 'SRT 字幕']]) {
      if (format === 'srt' && !job.subtitles) continue
      const button = element('button', 'button ' + (format === 'md' ? 'primary' : 'secondary'), label)
      button.type = 'button'
      button.dataset.format = format
      button.setAttribute('aria-label', '导出 ' + label)
      button.addEventListener('click', async () => {
        const focused = document.activeElement === button
        view.exporting = true
        view.exportStatus = ''
        view.exportError = ''
        paintExportOptions(view)
        try {
          if (await window.mygo.call('Desktop.Export', job.id, format)) view.exportStatus = '已保存 ' + label
        } catch (error) {
          view.exportError = error.message
        } finally {
          view.exporting = false
          if (transcriptView === view) {
            paintExportOptions(view)
            if (focused) restoreTranscriptFocus(button)
          }
        }
      })
      $('download-links').append(button)
    }
    paintTranscriptEditing(view, view.editing)
    pollTranscript(view)
  } catch (error) {
    if (transcriptView === view) $('transcript-body').textContent = error.message
  }
}

function drawWaveform() {
  const canvas = $('waveform')
  const w = canvas.clientWidth
  const h = canvas.clientHeight
  if (!w || !h) return
  const scale = Math.min(2, devicePixelRatio || 1)
  canvas.width = w * scale
  canvas.height = h * scale
  const ctx = canvas.getContext('2d')
  ctx.scale(scale, scale)
  const overview = document.body.classList.contains('overview')
  const x0 = w * (overview ? .29 : .41)
  const width = w - x0 - (overview ? 92 : 0)
  const middle = h * .49
  ctx.strokeStyle = '#a0c0ab20'
  ctx.lineWidth = 1
  for (let x = x0; x < w; x += 22) {
    ctx.beginPath(); ctx.moveTo(x, 17); ctx.lineTo(x, h - 17); ctx.stroke()
  }
  for (let y = 20; y < h - 10; y += 18) {
    ctx.beginPath(); ctx.moveTo(x0, y); ctx.lineTo(w, y); ctx.stroke()
  }
  const green = ctx.createLinearGradient(x0, 0, x0 + width, 0)
  green.addColorStop(0, '#60bd8b00')
  green.addColorStop(.36, '#61c99aa0')
  green.addColorStop(.78, '#cbf188')
  green.addColorStop(1, '#84d8a124')
  ctx.fillStyle = green
  const peaks = [[.18, .34, .073], [.38, .55, .083], [.63, .92, .093], [.82, .48, .074]]
  for (let x = x0, i = 0; x < x0 + width; x += 4.6, i++) {
    const t = (x - x0) / width
    const envelope = peaks.reduce((sum, [position, amplitude, spread]) => sum + amplitude * Math.exp(-((t - position) ** 2) / (2 * spread ** 2)), .06)
    const beat = .38 + .17 * Math.sin(i * 2.55) + .25 * Math.abs(Math.sin(i * .73) * Math.cos(i * 1.61)) + .23 * Math.abs(Math.sin(i * .14))
    const length = Math.max(3, h * .86 * envelope * beat)
    ctx.beginPath()
    if (ctx.roundRect) ctx.roundRect(x, middle - length / 2, 2.2, length, 1.1)
    else ctx.rect(x, middle - length / 2, 2.2, length)
    ctx.fill()
  }
  ctx.strokeStyle = '#cce8994a'
  ctx.beginPath(); ctx.moveTo(x0, middle); ctx.lineTo(w, middle); ctx.stroke()
  ctx.fillStyle = '#a0c4af6e'
  ctx.font = '9px ui-monospace, monospace'
  if (w > 760 && h > 155) for (const [x, label] of [[.48,'00:00'],[.63,'00:30'],[.78,'01:00'],[.93,'01:30']]) ctx.fillText(label, w * x, 25)
}
new ResizeObserver(drawWaveform).observe($('waveform'))

function syncJobs(fresh) {
  if (JSON.stringify(fresh) !== JSON.stringify(jobs)) {
    // On launch, existing work comes first. Respect a navigation or draft
    // made while the desktop bridge was loading.
    if (!location.hash && fresh.length && !pending.length && !choosing && !uploading &&
        document.activeElement === document.body && !$('course').value && !$('terms').value) {
      location.hash = 'tasks'
      view()
    }
    jobs = fresh
    paintJobs()
  }
}

function refresh() {
  if (document.hidden) return
  if (refreshing) {
    refreshAgain = true
    return refreshing
  }
  refreshing = (async () => {
    try {
      do {
        refreshAgain = false
        const fresh = await api('jobs')
        syncJobs(fresh)
        $('refresh-error').hidden = true
      } while (refreshAgain && !document.hidden)
    } catch {
      $('refresh-error').hidden = false
    } finally { refreshing = undefined }
  })()
  return refreshing
}
$('refresh-retry').addEventListener('click', refresh)
decorate()
view()
paintJobs()
api('settings').then(value => { config = value; paintConfig(); scheduleSuggestions() }).catch(() => { $('connection-label').textContent = '本机服务不可用' })
void refresh()
window.mygo.on('lecturewave:changed', () => { void refresh() })
setInterval(refresh, 3500)
document.addEventListener('visibilitychange', refresh)
