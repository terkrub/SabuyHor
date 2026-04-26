import { ConfigProvider, theme } from 'antd'
import thTH from 'antd/locale/th_TH'
import dayjs from 'dayjs'
import 'dayjs/locale/th'
import buddhistEra from 'dayjs/plugin/buddhistEra'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App.tsx'
import './index.css'

dayjs.extend(buddhistEra)
dayjs.locale('th')

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ConfigProvider
      locale={thTH}
      theme={{
        algorithm: theme.defaultAlgorithm,
        token: {
          colorPrimary: '#1e5a8a',
          colorInfo: '#0d9488',
          borderRadiusLG: 12,
          fontFamily:
            "'Noto Sans Thai', 'Inter', system-ui, -apple-system, sans-serif",
        },
      }}
    >
      <App />
    </ConfigProvider>
  </StrictMode>,
)
