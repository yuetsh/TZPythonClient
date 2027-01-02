import { createRouter, createWebHistory } from 'vue-router'
import OverviewTab from './OverviewTab.vue'
import ExamsTab from './ExamsTab.vue'
import ProctorTab from './ProctorTab.vue'
import StudentsTab from './StudentsTab.vue'
import SubmissionsTab from './SubmissionsTab.vue'
import ReportTab from './ReportTab.vue'
import SettingsTab from './SettingsTab.vue'

export const adminTabs = [
  { key: 'overview', label: '概览', path: '/' },
  { key: 'students', label: '学生名单', path: '/students' },
  { key: 'exams', label: '试卷与考试', path: '/exams' },
  { key: 'proctor', label: '监考', path: '/proctor' },
  { key: 'grading', label: '提交与成绩', path: '/grading' },
  { key: 'report', label: '数据中心上报', path: '/report' },
  { key: 'settings', label: '系统设置', path: '/settings' },
]

export const router = createRouter({
  history: createWebHistory('/admin'),
  routes: [
    { path: '/', name: 'overview', component: OverviewTab, meta: { tab: 'overview' } },
    { path: '/students', name: 'students', component: StudentsTab, meta: { tab: 'students' } },
    { path: '/exams', name: 'exams', component: ExamsTab, meta: { tab: 'exams' } },
    { path: '/proctor', name: 'proctor', component: ProctorTab, meta: { tab: 'proctor' } },
    { path: '/grading', name: 'grading', component: SubmissionsTab, meta: { tab: 'grading' } },
    { path: '/report', name: 'report', component: ReportTab, meta: { tab: 'report' } },
    { path: '/ai', redirect: '/report' },
    { path: '/settings', name: 'settings', component: SettingsTab, meta: { tab: 'settings' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})
