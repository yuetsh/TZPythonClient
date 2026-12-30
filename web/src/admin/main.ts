import '../shared/polyfills'
import { createApp, h } from 'vue'
import App from './App.vue'
import { router } from './router'
import NaiveRoot from '../shared/NaiveRoot.vue'
import { installNaive } from '../shared/naive'
import '../shared/base.css'
import './admin.css'

const app = createApp({ render: () => h(NaiveRoot, null, { default: () => h(App) }) })
installNaive(app)
app.use(router)
app.mount('#app')
