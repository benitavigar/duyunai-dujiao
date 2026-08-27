import { api } from './client'

export const trafficAPI = {
    trackPageView: (visitorID: string) => api.post('/traffic/page-view', {
        visitor_id: visitorID,
    }, {
        silentBusinessError: true,
    }),
}
