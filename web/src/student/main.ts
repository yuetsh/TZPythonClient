import '../shared/polyfills'
import { createApp, h } from 'vue'
import App from './App.vue'
import NaiveRoot from '../shared/NaiveRoot.vue'
import { installNaive } from '../shared/naive'
import '../shared/base.css'

const app = createApp({ render: () => h(NaiveRoot, null, { default: () => h(App) }) })
installNaive(app)
app.mount('#app')
