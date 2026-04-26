import { api } from './api'

export type Apartment = {
  id: string
  ownerId: string
  name: string
  address?: string
  description?: string
  totalRooms: number
  availableRooms: number
  monthlyRate: number
  waterRate: number
  electricRate: number
  createdAt: string
  updatedAt: string
}

export type CreateApartmentInput = {
  name: string
  address?: string
  description?: string
  totalRooms?: number
  availableRooms?: number
  monthlyRate?: number
  waterRate?: number
  electricRate?: number
}

export type UpdateApartmentInput = Partial<CreateApartmentInput>

export const apartments = {
  async list() {
    const data = await api<{ items: Apartment[] }>('/apartments')
    return data.items ?? []
  },
  get(id: string) {
    return api<Apartment>(`/apartments/${id}`)
  },
  create(input: CreateApartmentInput) {
    return api<Apartment>('/apartments', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  update(id: string, input: UpdateApartmentInput) {
    return api<Apartment>(`/apartments/${id}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    })
  },
  remove(id: string) {
    return api<void>(`/apartments/${id}`, { method: 'DELETE' })
  },
}
