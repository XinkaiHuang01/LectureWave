'use strict'

const $ = id => document.getElementById(id)
const paths = {
  wave: '<path d="M2 12h3l2-5 3 10 3-14 3 17 2-8h4"/>',
  layout: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M9 9v11"/>',
  layers: '<path d="m12 3 9 5-9 5-9-5 9-5Zm-9 9 9 5 9-5M3 16l9 5 9-5"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1-1.8 1.8-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5v.2h-2.6v-.2a1.7 1.7 0 0 0-1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1-1.8-1.8.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1h-.2v-2.6h.2a1.7 1.7 0 0 0 1.5-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1L9.4 6l.1.1a1.7 1.7 0 0 0 1.9.3 1.7 1.7 0 0 0 1-1.5v-.2H15v.2a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1 1.8 1.8-.1.1a1.7 1.7 0 0 0-.3 1.9 1.7 1.7 0 0 0 1.5 1h.2v2.6h-.2a1.7 1.7 0 0 0-1.5 1.6Z" transform="translate(-1.4 -.4)"/>',
  shield: '<path d="M12 22s7-3.5 7-10V5l-7-3-7 3v7c0 6.5 7 10 7 10Z"/><path d="m9 12 2 2 4-4"/>',
  'chevron-right': '<path d="m9 6 6 6-6 6"/>',
  video: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m10 9 5 3-5 3V9Z"/>',
  upload: '<path d="M12 16V4m-5 5 5-5 5 5M4 15v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4"/>',
  sliders: '<path d="M5 3v4m0 4v10M12 3v10m0 4v4m7-18v6m0 4v8M3 9h4m3 6h4m3-4h4"/>',
  folder: '<path d="M3 17V6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
  play: '<path d="m8 5 12 7-12 7V5Z"/>',
  inbox: '<path d="M5 4h14l3 9v5a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-5l3-9ZM2 13h6l2 3h4l2-3h6"/>',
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
  el.textContent = message
  el.hidden = !message
  el.classList.toggle('problem', problem)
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
let refreshing = false
const selectedJobs = new Set()
let lastSelectedId
let batchBusy = false
const mediaExtension = /\.(mp4|mov|m4v|mkv|webm|avi|flv|ts|mts|m2ts|mpg|mpeg|wmv|mp3|wav|m4a|aac|flac|ogg|opus|wma)$/i
const states = {
  queued: '等待处理', extracting: '提取音轨', sending: '上传音轨', submitting: '提交任务',
  recognizing: '云端识别', canceled: '已取消', uncertain: '待确认', done: '已完成', failed: '失败',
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
  $('connection-label').textContent = config.ready ? '已保存配置' : '待连接百炼'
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
  $('workspace-view').hidden = name === 'tasks'
  $('breadcrumb').textContent = name === 'tasks' ? '转写记录' : '转写工作台'
  for (const link of document.querySelectorAll('nav a')) {
    if (link.dataset.view === name) link.setAttribute('aria-current', 'page')
    else link.removeAttribute('aria-current')
  }
  if (hash === 'settings') void openSettings()
  if (name === 'workspace') drawWaveform()
}
window.addEventListener('hashchange', view)
$('connection').addEventListener('click', openSettings)
$('settings').addEventListener('close', () => {
  modelListRequest?.abort()
  $('api-key').value = ''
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
  button.disabled = true
  feedback('settings-feedback', '正在保存设置…')
  try {
    const values = Object.fromEntries(new FormData(event.currentTarget))
    values.autoFill = $('auto-fill').checked
    const previous = config
    config = await post('settings', values)
    if (previous.autoFill !== config.autoFill || previous.suggestionModel !== config.suggestionModel) scheduleSuggestions()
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
let termsRevision = 0

function cancelSuggestions() {
  clearTimeout(suggestionTimer)
  suggestionRequest?.abort()
  feedback('suggestion-feedback')
}

function scheduleSuggestions(delay = 0) {
  cancelSuggestions()
  if (!config.autoFill || uploading) return
  const course = $('course').value.trim()
  const item = pending[0]
  if (course ? $('terms').value.trim() : !item) return
  suggestionTimer = setTimeout(() => { void suggest(course, item) }, delay)
}

async function suggest(course, item) {
  const controller = new AbortController()
  suggestionRequest = controller
  const revision = termsRevision
  feedback('suggestion-feedback', course ? '正在生成专业热词…' : '正在根据文件名填写课程和热词…')
  try {
    const result = await post('suggestions', course ? { course } : { fileName: item.file.name }, controller.signal)
    if (controller.signal.aborted) return
    if (!course && !result.course) {
      feedback('suggestion-feedback')
      return
    }
    if (!course) {
      generatedCourse = result.course
      $('course').value = generatedCourse
    }
    if (revision === termsRevision && !$('terms').value.trim() && result.terms.length) {
      generatedTerms = result.terms.join('、')
      $('terms').value = generatedTerms
    }
    feedback('suggestion-feedback')
  } catch (error) {
    if (!controller.signal.aborted) feedback('suggestion-feedback', error.message + ' 可手动填写。', true)
  } finally {
    if (suggestionRequest === controller) suggestionRequest = undefined
  }
}

function clearGeneratedTerms() {
  if ($('terms').value === generatedTerms) $('terms').value = ''
  generatedTerms = ''
}

function firstFileChanged(previous) {
  if (previous === pending[0] || !config.autoFill) return
  if ($('course').value === generatedCourse) {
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
  termsRevision++
})

function acceptFiles(fileList) {
  const previous = pending[0]
  let skipped = 0
  for (const file of fileList) {
    if (!mediaExtension.test(file.name) || file.size > 5 * 1024 ** 3 || file.size === 0) { skipped++; continue }
    const identity = [file.path, file.size, file.lastModified].join('|')
    if (!pending.some(item => item.identity === identity)) pending.push({ file, identity, id: crypto.randomUUID() })
  }
  if (!config.autoFill && !$('course').value.trim() && pending[0]?.file.webkitRelativePath) {
    $('course').value = pending[0].file.webkitRelativePath.split('/')[0].slice(0, 50)
  }
  firstFileChanged(previous)
  feedback('import-feedback', skipped ? '已跳过 ' + skipped + ' 个格式不支持、为空或超过 5 GB 的文件。' : '', Boolean(skipped))
  paintFiles()
}
function paintFiles() {
  $('selected').hidden = !pending.length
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
    button.setAttribute('aria-label', '移除 ' + item.file.name)
    const icon = element('span')
    icon.dataset.icon = 'close'
    button.append(icon)
    row.append(filename, element('small', '', bytes(item.file.size)), button)
    list.append(row)
  }
  decorate(list)
  $('selected-list').replaceChildren(list)
  if (!uploading) $('start-label').textContent = pending.length > 1 ? '转写 ' + pending.length + ' 个文件' : '开始转写'
}
$('selected-list').addEventListener('click', event => {
  const remove = event.target.closest('button')?.dataset.remove
  if (!uploading && remove) {
    const previous = pending[0]
    pending = pending.filter(item => item.id !== remove)
    firstFileChanged(previous)
    paintFiles()
  }
})
$('clear-files').addEventListener('click', () => {
  if (uploading) return
  const previous = pending[0]
  pending = []
  firstFileChanged(previous)
  paintFiles()
  feedback('import-feedback')
})
for (const [button, folder] of [['choose-files', false], ['choose-folder', true]]) {
  $(button).addEventListener('click', async () => {
    if (uploading) return
    try { acceptFiles(await window.mygo.call('Desktop.Select', folder)) }
    catch (error) { feedback('import-feedback', error.message, true) }
  })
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
  if (uploading || !drop.contains(document.elementFromPoint(x, y))) return
  try { acceptFiles(await window.mygo.call('Desktop.Dropped', paths)) }
  catch (error) { feedback('import-feedback', error.message, true) }
})
function sendFile(item, params) {
  return window.mygo.call('Desktop.Enqueue', item.file.path, item.id, params.course, params.terms)
}
$('options').addEventListener('submit', async event => {
  event.preventDefault()
  if (uploading) return
  if (!pending.length) return feedback('import-feedback', '请先选择课程视频或音频。', true)
  if (!config.ready) {
    feedback('import-feedback', '请先填写百炼 API Key。', true)
    return openSettings()
  }
  const params = { course: $('course').value, terms: $('terms').value }
  const terms = new Set(params.terms.split(/[\n,，、;；]+/).map(word => word.trim()).filter(Boolean))
  if (terms.size > 40 || [...terms].join('').length > 350) {
    return feedback('import-feedback', '请将热词限制在 40 个、共 350 字以内。', true)
  }
  const total = pending.length
  const failures = []
  uploading = true
  cancelSuggestions()
  const progress = $('upload-progress')
  progress.hidden = false
  progress.max = total
  progress.value = 0
  for (const id of ['start', 'choose-files', 'choose-folder', 'clear-files', 'course', 'terms']) $(id).disabled = true
  feedback('import-feedback', '正在将文件交给本机处理…')
  try {
    for (const [index, item] of [...pending].entries()) {
      $('start-label').textContent = '导入 ' + (index + 1) + ' / ' + total
      try {
        await sendFile(item, params)
        pending = pending.filter(candidate => candidate.id !== item.id)
        paintFiles()
        void refresh()
      } catch (error) { failures.push(item.file.name + '：' + error.message) }
      progress.value = index + 1
    }
  } finally {
    uploading = false
    if (!pending.length && generatedCourse && $('course').value === generatedCourse) {
      $('course').value = ''
      generatedCourse = ''
      clearGeneratedTerms()
    }
    progress.hidden = true
    for (const id of ['start', 'choose-files', 'choose-folder', 'clear-files', 'course', 'terms']) $(id).disabled = false
    paintFiles()
    feedback('import-feedback', failures.length
      ? '已导入 ' + (total - failures.length) + ' 个。' + failures.length + ' 个未导入。' + failures[0]
      : '已将 ' + total + ' 个文件加入队列，可在下方查看进度。', Boolean(failures.length))
    void refresh()
  }
})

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
  group.append(track, element('small', 'job-progress-stage', label))
  return group
}

function visibleJobs() {
  const search = $('search').value.trim().toLocaleLowerCase()
  return jobs.filter(job => {
    const group = active.has(job.state) ? 'active' : job.state === 'done' ? 'done' : 'failed'
    return (filter === 'all' || filter === group) && (job.name + ' ' + job.course).toLocaleLowerCase().includes(search)
  })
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
  $('batch-count').textContent = '已选 ' + selected.length + ' 项'
  const needCorrect = selected.filter(job => !job.editing?.done && !job.editing?.running).length
  $('batch-correct').textContent = needCorrect ? '批量纠正 (' + needCorrect + ')' : '批量纠正'
  $('batch-correct').disabled = batchBusy || needCorrect === 0
  $('batch-export').disabled = batchBusy || selected.length === 0
  $('batch-format').disabled = batchBusy
  $('batch-clear').disabled = batchBusy
}

function paintJobs() {
  const validDone = new Set(jobs.filter(job => job.state === 'done').map(job => job.id))
  for (const id of Array.from(selectedJobs)) {
    if (!validDone.has(id)) selectedJobs.delete(id)
  }
  const counts = {
    all: jobs.length, active: jobs.filter(job => active.has(job.state)).length,
    done: jobs.filter(job => job.state === 'done').length,
    failed: jobs.filter(job => ['failed', 'uncertain'].includes(job.state)).length,
  }
  $('nav-count').hidden = !counts.active
  $('nav-count').textContent = counts.active
  $('record-summary').textContent = counts.all ? '共 ' + counts.all + ' 项 · ' + counts.done + ' 项已完成' : '上传的课程资料会显示在这里'
  for (const button of $('filters').querySelectorAll('button')) {
    const key = button.dataset.filter
    button.textContent = { all: '全部', active: '处理中', done: '已完成', failed: '待处理' }[key] + (counts[key] ? ' ' + counts[key] : '')
    button.setAttribute('aria-pressed', String(key === filter))
  }
  const visible = visibleJobs()
  $('empty').hidden = Boolean(visible.length)
  $('task-table').hidden = !visible.length
  $('empty-title').textContent = counts.all ? '没有匹配的任务' : '还没有转写任务'
  $('empty-copy').textContent = counts.all ? '更改搜索词或筛选条件。' : '添加课程回放后，可以在这里查看进度和导出文稿。'
  const fragment = document.createDocumentFragment()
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
    const name = element('td')
    name.append(element('div', 'job-name', job.name), element('div', 'job-sub', job.course + ' · ' + bytes(job.size)))
    if (job.message) name.append(element('div', 'job-sub job-note', job.message))
    const status = element('td')
    if (active.has(job.state)) {
      status.append(transcriptionProgress(job.state))
    } else if (job.state === 'done' && job.editing?.running) {
      const progress = job.editing.totalBatches ? ' ' + job.editing.completedBatches + '/' + job.editing.totalBatches : ''
      status.append(element('span', 'status correcting', '纠错中' + progress))
    } else if (job.state === 'done' && job.editing?.done) {
      status.append(element('span', 'status done', '已纠错'))
    } else {
      status.append(element('span', 'status ' + job.state, states[job.state] || job.state))
    }
    const action = element('td', 'job-actions')
    const label = job.state === 'done' ? '查看文稿' : job.state === 'uncertain' && job.canQuery ? '查询原任务' : job.retryable ? '重试' : ''
    if (label) {
      const button = element('button', 'text-button', label)
      button.type = 'button'
      button.dataset.job = job.id
      button.dataset.action = job.state === 'done' ? 'open' : 'retry'
      action.append(button)
    }
    if (active.has(job.state) || job.state === 'uncertain') {
      const cancel = element('button', 'text-button', '取消')
      cancel.type = 'button'
      cancel.dataset.job = job.id
      cancel.dataset.action = 'cancel'
      action.append(cancel)
    }
    if (!action.childElementCount) action.append(document.createTextNode('—'))
    row.append(selectCell, name, element('td', '', duration(job.duration)), status, action)
    fragment.append(row)
  }
  $('jobs').replaceChildren(fragment)
  paintBatchBar(visible)
}
$('filters').addEventListener('click', event => {
  const key = event.target.closest('button')?.dataset.filter
  if (key) { filter = key; paintJobs() }
})
$('search').addEventListener('input', paintJobs)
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
  selectedJobs.clear()
  lastSelectedId = undefined
  feedback('records-feedback')
  paintJobs()
})
$('batch-correct').addEventListener('click', async () => {
  const ids = jobs.filter(job => job.state === 'done' && selectedJobs.has(job.id)).map(job => job.id)
  if (!ids.length || batchBusy) return
  batchBusy = true
  paintBatchBar()
  feedback('records-feedback', '正在启动批量纠正…')
  try {
    const result = await post('jobs/editing', { ids })
    if (result.started > 0) {
      const notes = ['已开始纠正 ' + result.started + ' 篇文稿。']
      if (result.alreadyDone) notes.push('跳过 ' + result.alreadyDone + ' 篇已纠错')
      if (result.alreadyRunning) notes.push('跳过 ' + result.alreadyRunning + ' 篇纠错中')
      feedback('records-feedback', notes.join(' '))
    } else {
      feedback('records-feedback', '所选文稿均已纠错或正在纠错中。')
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
  const ids = jobs.filter(job => job.state === 'done' && selectedJobs.has(job.id)).map(job => job.id)
  if (!ids.length || batchBusy) return
  const format = $('batch-format').value
  batchBusy = true
  paintBatchBar()
  feedback('records-feedback')
  try {
    const result = await window.mygo.call('Desktop.ExportBatch', ids, format)
    if (!result?.canceled) {
      const notes = ['已导出 ' + result.exported + ' 篇文稿。']
      if (result.skippedRunning) notes.push('跳过 ' + result.skippedRunning + ' 篇正在纠错的文稿')
      if (result.skippedNoSubtitles) notes.push('跳过 ' + result.skippedNoSubtitles + ' 篇无字幕文稿')
      feedback('records-feedback', notes.join(' '))
    }
  } catch (error) {
    feedback('records-feedback', error.message, true)
  } finally {
    batchBusy = false
    paintBatchBar()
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
  if (!job) return
  if (button.dataset.action === 'open') return showTranscript(job)
  button.disabled = true
  try { await post('jobs/' + job.id + '/' + button.dataset.action); await refresh() }
  catch (error) { button.textContent = error.message }
  finally { button.disabled = false }
})
let transcriptView
let transcriptTimer
const reduceProgressMotion = matchMedia('(prefers-reduced-motion: reduce)')
function paintCorrectionProgress(view, editing) {
  const panel = $('correction-progress')
  const bar = $('correction-bar')
  const percent = $('correction-percent')
  const completed = editing.completedBatches
  const total = editing.totalBatches
  cancelAnimationFrame(view.progressFrame)
  panel.hidden = !(editing.running || (editing.done && editing.correction))
  if (panel.hidden) {
    view.progress = undefined
    return
  }

  const now = performance.now()
  const confirmed = editing.done ? 100 : (total ? Math.min(99.9, completed * 100 / total) : 0)
  const progress = view.progress ?? { value: confirmed, lastFrame: now }
  if (progress.completed !== completed || progress.total !== total) {
    progress.batchObserved = now
    progress.completed = completed
    progress.total = total
  }
  view.progress = progress
  const state = $('correction-progress-state')
  const label = editing.done ? '纠错完成' : '正在纠错…'
  if (state.textContent !== label) state.textContent = label

  function draw(time) {
    const elapsed = Math.max(0, time - progress.batchObserved)
    // Only estimate within the current batch. Confirmed batches come from the server.
    const batchFraction = elapsed / (elapsed + 5000)
    const target = editing.done ? 100 : Math.min(99.9, confirmed + (total ? batchFraction * 100 / total : 0))
    const delta = Math.max(0, time - progress.lastFrame)
    progress.value = reduceProgressMotion.matches ? confirmed
      : Math.max(progress.value, progress.value + (target - progress.value) * (1 - Math.exp(-delta / 230)))
    if (editing.done && 100 - progress.value < 0.05) progress.value = 100
    progress.lastFrame = time
    bar.value = progress.value
    const value = progress.value === 100 ? '100%' : (Math.floor(progress.value * 10) / 10).toFixed(1) + '%'
    if (percent.textContent !== value) percent.textContent = value
    if (progress.value < 100 && !reduceProgressMotion.matches) view.progressFrame = requestAnimationFrame(draw)
  }
  draw(now)
}

function paintTranscriptEditing(view, editing) {
  if (transcriptView !== view) return
  if (editing.running && !view.editing?.running) view.progress = undefined
  view.editing = editing
  $('correct-terms').checked = editing.correction
  $('correct-terms').disabled = view.busy || editing.rerunning
  $('rerun-correction').hidden = !editing.rerunAvailable
  $('rerun-correction').disabled = view.busy
  $('cancel-correction').hidden = !editing.running
  $('cancel-correction').disabled = view.busy
  $('transcript-editing').hidden = false
  const markdown = $('download-links').querySelector('[data-markdown]')
  if (markdown) {
    if (editing.running && (editing.correction || editing.rerunning)) {
      markdown.removeAttribute('href')
      markdown.setAttribute('aria-disabled', 'true')
    } else {
      markdown.href = '#'
      markdown.removeAttribute('aria-disabled')
    }
  }
  paintCorrectionProgress(view, editing)
  feedback('transcript-feedback', editing.error, Boolean(editing.error))
}

async function renderTranscript(view) {
  const revision = view.revision
  const result = await api(view.path + '/result?view=1')
  if (transcriptView !== view || revision !== view.revision) return
  const fragment = document.createDocumentFragment()
  for (const segment of result.segments) {
    if (!segment.text) continue
    const p = element('p')
    const time = Number.isFinite(segment.start_time) ? duration(segment.start_time / 1000) : '—'
    p.append(element('time', '', time), element('span', '', segment.text))
    fragment.append(p)
  }
  if (!fragment.childElementCount) fragment.append(element('p', '', result.text || '没有可显示的正文。'))
  $('transcript-body').replaceChildren(fragment)
  paintTranscriptEditing(view, result.editing)
}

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
  view.busy = true
  view.revision++
  clearTimeout(transcriptTimer)
  $('correct-terms').disabled = $('rerun-correction').disabled = $('cancel-correction').disabled = true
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
      pollTranscript(view)
    }
  }
}
$('correct-terms').addEventListener('change', event => { void changeTranscriptEditing({ correction: event.target.checked }) })
$('rerun-correction').addEventListener('click', () => { void changeTranscriptEditing({ rerun: true }) })
$('cancel-correction').addEventListener('click', () => { void changeTranscriptEditing({ cancel: true }) })
$('transcript').addEventListener('close', () => {
  clearTimeout(transcriptTimer)
  cancelAnimationFrame(transcriptView?.progressFrame)
  transcriptView = undefined
})

async function showTranscript(job) {
  const view = { path: 'jobs/' + job.id, revision: 0 }
  transcriptView = view
  $('transcript-title').textContent = job.name
  $('transcript-course').textContent = job.course + ' · ' + duration(job.duration)
  $('transcript-body').replaceChildren(element('p', '', '正在读取文稿…'))
  $('download-links').replaceChildren()
  $('transcript-editing').hidden = true
  $('transcript').showModal()
  try {
    await renderTranscript(view)
    if (transcriptView !== view) return
    for (const [format, label] of [['md', 'Markdown'], ['txt', 'TXT'], ['srt', 'SRT 字幕']]) {
      if (format === 'srt' && !job.subtitles) continue
      const link = element('a', 'button secondary', label)
      link.href = '#'
      link.addEventListener('click', async event => {
        event.preventDefault()
        if (link.hasAttribute('aria-disabled')) return
        try { await window.mygo.call('Desktop.Export', job.id, format) }
        catch (error) { if (transcriptView === view) feedback('transcript-feedback', error.message, true) }
      })
      if (format === 'md') link.dataset.markdown = ''
      $('download-links').append(link)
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
  const x0 = w * (w < 570 ? .34 : .38)
  const width = w - x0
  const middle = h * .53
  ctx.strokeStyle = '#a0c0ab1b'
  ctx.lineWidth = 1
  for (let x = x0; x < w; x += 22) {
    ctx.beginPath(); ctx.moveTo(x, 17); ctx.lineTo(x, h - 17); ctx.stroke()
  }
  for (let y = 20; y < h - 10; y += 18) {
    ctx.beginPath(); ctx.moveTo(x0, y); ctx.lineTo(w, y); ctx.stroke()
  }
  const green = ctx.createLinearGradient(x0, 0, w, 0)
  green.addColorStop(0, '#60bd8b00')
  green.addColorStop(.36, '#61c99aa0')
  green.addColorStop(.78, '#cbf188')
  green.addColorStop(1, '#84d8a124')
  ctx.fillStyle = green
  const peaks = [[.18, .34, .073], [.38, .55, .083], [.63, .92, .093], [.82, .48, .074]]
  for (let x = x0, i = 0; x < w; x += 4.4, i++) {
    const t = (x - x0) / width
    const envelope = peaks.reduce((sum, [position, amplitude, spread]) => sum + amplitude * Math.exp(-((t - position) ** 2) / (2 * spread ** 2)), .06)
    const beat = .38 + .17 * Math.sin(i * 2.55) + .25 * Math.abs(Math.sin(i * .73) * Math.cos(i * 1.61)) + .23 * Math.abs(Math.sin(i * .14))
    const length = Math.max(3, h * .78 * envelope * beat)
    ctx.beginPath()
    if (ctx.roundRect) ctx.roundRect(x, middle - length / 2, 2.2, length, 1.1)
    else ctx.rect(x, middle - length / 2, 2.2, length)
    ctx.fill()
  }
  ctx.strokeStyle = '#cce8994a'
  ctx.beginPath(); ctx.moveTo(x0, middle); ctx.lineTo(w, middle); ctx.stroke()
  ctx.fillStyle = '#a0c4af6e'
  ctx.font = '9px ui-monospace, monospace'
  if (w > 620) for (const [x, label] of [[.48,'00:00'],[.63,'00:30'],[.78,'01:00'],[.93,'01:30']]) ctx.fillText(label, w * x, 25)
}
new ResizeObserver(drawWaveform).observe($('waveform'))
async function refresh() {
  if (refreshing || document.hidden) return
  refreshing = true
  try {
    const fresh = await api('jobs')
    if (JSON.stringify(fresh) !== JSON.stringify(jobs)) {
      jobs = fresh
      paintJobs()
    }
  } catch { /* Keep the visible history while the local service reconnects. */ }
  finally { refreshing = false }
}
decorate()
view()
api('settings').then(value => { config = value; paintConfig(); scheduleSuggestions() }).catch(() => { $('connection-label').textContent = '本机服务不可用' })
void refresh()
window.mygo.on('lecturewave:changed', () => { void refresh() })
setInterval(refresh, 3500)
document.addEventListener('visibilitychange', refresh)
