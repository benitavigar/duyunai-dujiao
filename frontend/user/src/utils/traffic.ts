import { trafficAPI } from '../api/traffic'

const VISITOR_ID_STORAGE_KEY = 'dujiao_visitor_id'
let memoryVisitorID = ''

const isValidVisitorID = (value: string) => value.length >= 16 && value.length <= 128

const createVisitorID = () => {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
        return crypto.randomUUID()
    }
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}-${Math.random().toString(36).slice(2)}`
}

const getVisitorID = () => {
    if (isValidVisitorID(memoryVisitorID)) return memoryVisitorID

    try {
        const stored = localStorage.getItem(VISITOR_ID_STORAGE_KEY) || ''
        if (isValidVisitorID(stored)) {
            memoryVisitorID = stored
            return stored
        }
    } catch {
        // Storage can be disabled by privacy settings; the in-memory ID still supports the current visit.
    }

    memoryVisitorID = createVisitorID()
    try {
        localStorage.setItem(VISITOR_ID_STORAGE_KEY, memoryVisitorID)
    } catch {
        // Keep the generated ID in memory when persistent storage is unavailable.
    }
    return memoryVisitorID
}

export const trackPageView = async () => {
    try {
        await trafficAPI.trackPageView(getVisitorID())
    } catch {
        // Analytics must never interrupt storefront navigation.
    }
}
