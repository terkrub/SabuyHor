import { api } from './api'

/** Status of the apartment's digital-meter API key (never the key itself —
 *  the raw key is returned exactly once, at generation). */
export type MeterApiKeyStatus = {
  exists: boolean
  prefix?: string
  createdAt?: string
  lastUsedAt?: string | null
}

export type GeneratedMeterApiKey = {
  apiKey: string
  prefix: string
  createdAt: string
}

export const meterApiKeyApi = {
  fetch(apartmentId: string): Promise<MeterApiKeyStatus> {
    return api<MeterApiKeyStatus>(`/apartments/${apartmentId}/meter-api-key`)
  },
  generate(apartmentId: string): Promise<GeneratedMeterApiKey> {
    return api<GeneratedMeterApiKey>(
      `/apartments/${apartmentId}/meter-api-key`,
      { method: 'POST' },
    )
  },
  revoke(apartmentId: string): Promise<{ revoked: boolean }> {
    return api<{ revoked: boolean }>(
      `/apartments/${apartmentId}/meter-api-key`,
      { method: 'DELETE' },
    )
  },
}
