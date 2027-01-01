/* global window, document, URL */
// Adds a floating chat button to any page: <script src="https://…/widget.js" async></script>
;(function () {
  var script = document.currentScript
  if (!script || window.supportWidgetLoaded) return
  window.supportWidgetLoaded = true
  // The chat lives where this script was loaded from, not on the host page.
  var chatOrigin = new URL(script.src).origin

  var host = document.createElement('div')
  // Shadow DOM keeps our styles and the host page's styles apart.
  var root = host.attachShadow({ mode: 'open' })
  root.innerHTML =
    '<style>' +
    ':host{all:initial}' +
    'button{position:fixed;right:20px;bottom:20px;z-index:2147483000;width:56px;height:56px;padding:0;border:0;' +
    'border-radius:50%;background:oklch(0.45 0.08 200);color:#fff;cursor:pointer;display:flex;align-items:center;' +
    'justify-content:center;box-shadow:0 4px 16px rgba(0,0,0,.24)}' +
    'button:focus-visible{outline:3px solid oklch(0.45 0.08 200);outline-offset:3px}' +
    '.dot{position:absolute;top:2px;right:2px;width:12px;height:12px;border-radius:50%;border:2px solid #fff;' +
    'background:oklch(0.52 0.18 27)}' +
    '.dot[hidden]{display:none}' +
    '.panel{position:fixed;right:20px;bottom:88px;z-index:2147483000;width:380px;height:600px;' +
    'max-height:calc(100vh - 112px);max-height:calc(100dvh - 112px);border-radius:10px;overflow:hidden;' +
    'background:#fff;box-shadow:0 8px 32px rgba(0,0,0,.24);transition:opacity .15s,transform .15s,visibility .15s}' +
    // visibility (not display:none) keeps the iframe's layout, so its scroll position survives closing.
    '.panel:not(.open){visibility:hidden;opacity:0;transform:translateY(8px)}' +
    'iframe{display:block;width:100%;height:100%;border:0}' +
    '@media (max-width:480px),(max-height:480px){' +
    '.panel{inset:0;width:100%;height:100%;height:100dvh;max-height:none;border-radius:0}' +
    // The chat has its own close button when it covers the whole screen.
    'button[aria-expanded=true]{display:none}}' +
    '@media (prefers-color-scheme:dark){button{background:oklch(0.74 0.09 195);color:oklch(0.19 0.01 220)}' +
    '.panel{background:oklch(0.19 0.01 220)}}' +
    '@media (prefers-reduced-motion:reduce){.panel{transition:none}}' +
    '</style>' +
    '<div class="panel" id="panel"></div>' +
    '<button type="button" aria-expanded="false" aria-controls="panel">' +
    '<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" ' +
    'stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    '<path d="M21 11.5a8.5 8.5 0 0 1-12.4 7.6L3 21l1.9-5.6A8.5 8.5 0 1 1 21 11.5z"/></svg>' +
    '<span class="dot" hidden></span></button>'

  var button = root.querySelector('button')
  var panel = root.querySelector('.panel')
  var dot = root.querySelector('.dot')
  var frame = null
  var isOpen = false

  function setLabel() {
    var label = isOpen ? 'Đóng khung chat' : 'Mở khung chat hỗ trợ'
    button.setAttribute('aria-label', dot.hidden ? label : label + ', có tin nhắn mới')
  }

  function tellChat() {
    var message = { source: 'support-widget', type: isOpen ? 'open' : 'close' }
    frame.contentWindow.postMessage(message, chatOrigin)
  }

  function setOpen(open) {
    isOpen = open
    // Load the chat on first open only, then keep it so the conversation stays alive.
    var isFirstLoad = !frame
    if (isFirstLoad) {
      frame = document.createElement('iframe')
      frame.title = 'Khung chat hỗ trợ'
      frame.src = chatOrigin + '/chat?host=' + encodeURIComponent(window.location.origin)
      panel.appendChild(frame)
    }
    panel.classList.toggle('open', open)
    button.setAttribute('aria-expanded', String(open))
    if (open) dot.hidden = true
    setLabel()
    // A new iframe is not listening yet; it sends "ready" when it is.
    if (!isFirstLoad) tellChat()
    if (open) frame.focus()
    else button.focus()
  }

  button.addEventListener('click', function () {
    setOpen(!isOpen)
  })
  document.addEventListener('keydown', function (event) {
    if (event.key === 'Escape' && isOpen) setOpen(false)
  })
  window.addEventListener('message', function (event) {
    // Accept messages from our own iframe only.
    if (!frame || event.source !== frame.contentWindow || event.origin !== chatOrigin) return
    if (!event.data || event.data.source !== 'support-chat') return
    if (event.data.type === 'ready') tellChat()
    if (event.data.type === 'close' && isOpen) setOpen(false)
    if (event.data.type === 'unread' && !isOpen) {
      dot.hidden = false
      setLabel()
    }
  })

  setLabel()
  ;(document.body || document.documentElement).appendChild(host)
})()
