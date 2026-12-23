import { createApp, h } from 'vue'
import { NConfigProvider, NDialogProvider, NMessageProvider, zhCN, dateZhCN } from 'naive-ui'
import App from './App.vue'
import './style.css'

const colors = {
  primaryColor: '#146a55',
  primaryColorHover: '#0d5946',
  primaryColorPressed: '#0b4b3b',
  borderRadius: '10px',
  textColorBase: '#172c28',
  fontFamily: 'inherit',
}
createApp({
  render: () =>
    h(
      NConfigProvider,
      { locale: zhCN, dateLocale: dateZhCN, themeOverrides: { common: colors } },
      {
        default: () =>
          h(NDialogProvider, null, {
            default: () => h(NMessageProvider, null, { default: () => h(App) }),
          }),
      }
    ),
}).mount('#app')
