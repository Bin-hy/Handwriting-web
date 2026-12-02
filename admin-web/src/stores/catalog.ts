import { defineStore } from 'pinia'
import { api } from '@/api/http'
import type { ListResponse, Product } from '@/types'

export const useCatalog = defineStore('catalog', {
  state: () => ({
    products: [] as Product[],
    currentProductId: localStorage.getItem('product_id') || '',
    loaded: false,
  }),
  getters: {
    currentProduct(state): Product | undefined {
      return state.products.find((p) => p.id === state.currentProductId) || state.products[0]
    },
  },
  actions: {
    async load() {
      if (this.loaded) return
      const res = await api<ListResponse<Product>>('/products')
      this.products = res.items
      if (!this.currentProductId && this.products.length > 0) {
        this.setProduct(this.products[0].id)
      }
      this.loaded = true
    },
    setProduct(id: string) {
      this.currentProductId = id
      localStorage.setItem('product_id', id)
    },
  },
})
