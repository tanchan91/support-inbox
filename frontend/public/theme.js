/* global document, localStorage, matchMedia */
// Same rules as src/hooks/ThemeProvider.tsx.
;(function () {
  var theme = null
  try {
    theme = localStorage.getItem('inbox.theme')
  } catch {
    // Browser blocks localStorage: follow the system theme.
  }
  var dark = theme === 'dark' || (theme !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.classList.toggle('dark', dark)
})()
