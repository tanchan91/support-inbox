/* global document, localStorage, matchMedia */
// Cùng quy tắc với src/hooks/ThemeProvider.tsx.
;(function () {
  var theme = null
  try {
    theme = localStorage.getItem('inbox.theme')
  } catch {
    // Trình duyệt chặn localStorage: theo hệ thống.
  }
  var dark = theme === 'dark' || (theme !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.classList.toggle('dark', dark)
})()
