import { defineStore } from 'pinia'
import { api, setCsrf } from '@/api/http'
import type { Admin } from '@/types'

interface LoginResponse {
  requires_totp: boolean
  csrf_token?: string
  admin?: Admin
}

export const useSession = defineStore('session', {
  state: () => ({
    admin: null as Admin | null,
    csrf: '',
    permissions: [] as string[],
    bootstrapped: false,
  }),
  getters: {
    loggedIn: (state) => !!state.admin,
  },
  actions: {
    hasPermission(permission: string) {
      return this.permissions.includes(permission)
    },
    setSession(admin: Admin, csrf: string, permissions: string[] = []) {
      this.admin = admin
      this.csrf = csrf
      this.permissions = permissions
      setCsrf(csrf)
    },
    clear() {
      this.admin = null
      this.csrf = ''
      this.permissions = []
      setCsrf('')
    },
    async bootstrap() {
      if (this.bootstrapped) return
      this.bootstrapped = true
      try {
        const me = await api<{ admin: Admin; csrf_token: string; permissions: string[] }>('/auth/me')
        this.setSession(me.admin, me.csrf_token, me.permissions)
      } catch {
        this.clear()
      }
    },
    async login(username: string, password: string, totp = ''): Promise<LoginResponse> {
      const res = await api<LoginResponse>('/auth/login', {
        method: 'POST',
        body: JSON.stringify({ username, password, totp_code: totp }),
      })
      if (res.requires_totp) return res
      if (res.admin && res.csrf_token) {
        this.setSession(res.admin, res.csrf_token, [])
        // refresh permissions from /me
        const me = await api<{ admin: Admin; csrf_token: string; permissions: string[] }>('/auth/me')
        this.setSession(me.admin, me.csrf_token, me.permissions)
      }
      return res
    },
    async logout() {
      try {
        await api('/auth/logout', { method: 'POST' })
      } catch {
        // ignore
      }
      this.clear()
    },
  },
})
