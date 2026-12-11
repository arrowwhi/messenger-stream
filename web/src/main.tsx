import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@/shared/styles/global.css'
// Модуль темы применяет её при импорте и дальше следит за системной темой.
import '@/shared/theme/theme'
import { App } from '@/app/App'

const root = document.getElementById('root')
if (!root) throw new Error('Элемент #root не найден в index.html')

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
