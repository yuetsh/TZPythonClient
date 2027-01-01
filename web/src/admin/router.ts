import { createRouter, createWebHistory } from 'vue-router'
import OverviewTab from './OverviewTab.vue'
import ExamsTab from './ExamsTab.vue'
import StudentsTab from './StudentsTab.vue'
import SubmissionsTab from './SubmissionsTab.vue'
import AITab from './AITab.vue'
import SettingsTab from './SettingsTab.vue'

export const adminTabs = [
  { key: 'overview', label: '概览', path: '/' },
  { key: 'students', label: '考生名单', path: '/students' },
  { key: 'exams', label: '试卷与考试', path: '/exams' },
  { key: 'grading', label: '提交与阅卷', path: '/grading' },
  { key: 'ai', label: 'AI阅卷与上报', path: '/ai' },
  { key: 'settings', label: '系统设置', path: '/settings' },
]

export const router = createRouter({
  history: createWebHistory('/admin'),
  routes: [
    { path: '/', name: 'overview', component: OverviewTab, meta: { tab: 'overview' } },
    { path: '/students', name: 'students', component: StudentsTab, meta: { tab: 'students' } },
    { path: '/exams', name: 'exams', component: ExamsTab, meta: { tab: 'exams' } },
    { path: '/grading', name: 'grading', component: SubmissionsTab, meta: { tab: 'grading' } },
    { path: '/ai', name: 'ai', component: AITab, meta: { tab: 'ai' } },
    { path: '/settings', name: 'settings', component: SettingsTab, meta: { tab: 'settings' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})
