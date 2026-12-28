// Run from the project root with osascript -l JavaScript qa/hotwords.js
// Exercise the importer with a deferred local bridge. No media or HTTP calls.
ObjC.import('JavaScriptCore')
function run() {
  const app = ObjC.unwrap($.NSString.stringWithContentsOfFileEncodingError('frontend/app.js', $.NSUTF8StringEncoding, null))
  const between = (start, end) => {
    const i = app.indexOf(start)
    const j = app.indexOf(end, i)
    if (i < 0 || j < 0) throw Error('Missing importer section ' + start)
    return app.slice(i, j)
  }
  const js = $.JSContext.alloc.init
  const code = `
const terms = ['特征值', '矩阵']
let config = { ready: true, autoFill: true }
const fields = {}, requests = [], queue = []
const $ = id => fields[id] ||= {
  value: '', hidden: true,
  addEventListener(k, f) { this[k] = f },
  setAttribute() {}, focus() {}, classList: { toggle() {} }
}
const feedback = (id, msg) => $(id).textContent = msg
class AbortController {
  constructor() { this.signal = {} }
  abort() { this.signal.aborted = true }
}
let pending = [], uploading = false, choosing = false, filter, timer, result
const setTimeout = fn => timer = fn
const clearTimeout = () => { timer = null }
const post = (_, input) => new Promise((resolve, reject) => requests.push({ input, resolve, reject }))
const window = { mygo: { call: async (_, file, id, course, words) => {
  queue.push(words)
  return { id }
} } }
const noop = () => {}
const paintFiles = noop, refresh = noop, paintJobs = noop, view = noop, queueFeedback = noop
const location = {}, document = { querySelector: () => true }
${between("let suggestionTimer", "function paintStart")}
${between("function lockImport", "function transcriptionProgress")}
function select() {
  pending = [{ id: 1, file: { name: 'a' } }, { id: 2, file: { name: 'b' } }]
  $('terms').value = ''
}
function check(ok, label) {
  if (!ok) throw Error(label)
}

async function test() {
  select()
  $('course').value = 'course'
  scheduleSuggestions(750)
  const wait = importFiles()
  void importFiles()
  check(requests.length === 1 && !timer && !queue.length && $('start').disabled, 'pending debounce')
  check(requests[0].input.course === 'course' && !requests[0].input.fileName, 'course takes precedence')
  requests[0].resolve({ terms })
  await wait
  check(queue.length === 2 && queue.every(v => v === terms.join('、')), 'one generation per batch')

  select()
  scheduleSuggestions()
  timer()
  scheduleSuggestions()
  const join = importFiles()
  check(requests.length === 2 && queue.length === 2, 'join in-flight request')
  requests[1].reject(new Error('offline'))
  await join
  check(queue.length === 2 && pending.length === 2 && !uploading && !$('start').disabled, 'failure recovery')
  const empty = importFiles()
  requests[2].resolve({ terms: [] })
  await empty
  check(queue.length === 2 && pending.length === 2, 'empty result')
  const retry = importFiles()
  requests[3].resolve({ terms })
  await retry
  check(queue.length === 4 && requests.length === 4, 'explicit retry')

  select()
  scheduleSuggestions()
  timer()
  $('terms').value = 'manual'
  $('terms').input()
  requests[4].resolve({ terms })
  await importFiles()
  check(queue.slice(4).join(',') === 'manual,manual' && requests.length === 5, 'manual precedence')
  select()
  config.autoFill = false
  await importFiles()
  check(queue.length === 8 && requests.length === 5 && !queue[7], 'opt-out')

  select()
  config.autoFill = true
  $('course').value = ''
  const auto = importFiles()
  check(requests[5].input.fileName === 'a', 'missing course uses first filename')
  requests[5].resolve({ course: 'example', terms })
  await auto
  check(queue.length === 10 && !$('terms').value && !$('course').value, 'clear generated fields')

  select()
  $('terms').value = '，；'
  const changed = importFiles()
  config = { ready: true, autoFill: false }
  cancelSuggestions()
  requests[6].resolve({ course: 'stale', terms })
  await changed
  check(queue.length === 10 && pending.length === 2 && !$('course').value && !uploading, 'settings changed in flight')

  config.autoFill = true
  const generated = requestSuggestions()
  requests[7].resolve({ course: 'first file', terms })
  await generated
  check($('course').value === 'first file' && termList().length === 2, 'filename suggestion')
  config.autoFill = false
  const previous = pending.shift()
  firstFileChanged(previous)
  check(!$('course').value && !termList().length && !timer, 'removed filename after opt-out')
  $('course').value = 'manual course'
  $('terms').value = 'manual terms'
  firstFileChanged(pending.shift())
  check($('course').value === 'manual course' && $('terms').value === 'manual terms', 'preserve manual fields')
}
test().then(() => result = 'PASS', e => result = e.message)
`
  js.evaluateScript(code)
  const result = ObjC.unwrap(js.evaluateScript('result').toObject)
  if (result !== 'PASS') throw Error(result || 'import script failed')
  return result
}
