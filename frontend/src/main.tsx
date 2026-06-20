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
          colorInfo: '#0f766e',
          colorSuccess: '#0f766e',
          colorWarning: '#d97706',
          colorError: '#e11d48',
          colorBgLayout: '#eef2f6',
          borderRadius: 10,
          borderRadiusLG: 14,
          fontFamily:
            "'Noto Sans Thai', 'Inter', system-ui, -apple-system, sans-serif",
        },
        components: {
          Card: { borderRadiusLG: 14 },
          Button: { fontWeight: 500, primaryShadow: 'none' },
          Segmented: { borderRadius: 8 },
          Tabs: { titleFontSize: 15 },
          Statistic: { titleFontSize: 13 },
        },
      }}
    >
      <App />
    </ConfigProvider>
  </StrictMode>,
)
