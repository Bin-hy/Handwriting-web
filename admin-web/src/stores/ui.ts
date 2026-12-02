import { defineStore } from 'pinia'

export const useUi = defineStore('ui', {
  state: () => ({
    dark: localStorage.getItem('theme') === 'dark',
    collapsed: false,
  }),
  actions: {
    toggleDark() {
      this.dark = !this.dark
      localStorage.setItem('theme', this.dark ? 'dark' : 'light')
    },
    toggleCollapsed() {
      this.collapsed = !this.collapsed
    },
  },
})
