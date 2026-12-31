import type { App } from 'vue'
import type { GlobalThemeOverrides } from 'naive-ui'
import {
  NAlert,
  NButton,
  NCheckbox,
  NCheckboxGroup,
  NDatePicker,
  NInput,
  NInputNumber,
  NModal,
  NRadio,
  NRadioGroup,
  NSelect,
  NSpin,
  NSwitch,
  NTag,
  NTimePicker,
  NUpload,
  NUploadDragger,
} from 'naive-ui'

const components = {
  NAlert,
  NButton,
  NCheckbox,
  NCheckboxGroup,
  NDatePicker,
  NInput,
  NInputNumber,
  NModal,
  NRadio,
  NRadioGroup,
  NSelect,
  NSpin,
  NSwitch,
  NTag,
  NTimePicker,
  NUpload,
  NUploadDragger,
}

export function installNaive(app: App) {
  for (const [name, comp] of Object.entries(components)) {
    app.component(name, comp)
  }
}

export const themeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#2563eb',
    primaryColorHover: '#1d4ed8',
    primaryColorPressed: '#1e40af',
    primaryColorSuppl: '#2563eb',
    borderRadius: '8px',
    fontFamily: '"Microsoft YaHei", "PingFang SC", system-ui, -apple-system, "Segoe UI", sans-serif',
    fontSize: '14px',
  },
  Button: {
    borderRadiusSmall: '8px',
    borderRadiusMedium: '8px',
  },
  Input: {
    borderRadius: '8px',
  },
  Select: {
    peers: {
      InternalSelection: {
        borderRadius: '8px',
      },
    },
  },
  Card: {
    borderRadius: '12px',
  },
  Modal: {
    borderRadius: '12px',
  },
  Dialog: {
    borderRadius: '12px',
  },
}
