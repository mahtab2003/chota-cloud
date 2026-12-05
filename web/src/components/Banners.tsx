import { useEffect, useState } from 'react'
import { api, type BannerSlot } from '../api'

/** Phase 6 ad-banner slots (Plan v2 §12): rendered from the panel
 * config the API serves; the creative provider is a FAKE house-ads
 * provider until the owner supplies a real ad network. Tiers see
 * different slots (Premium sees none). */
export default function Banners({ slot }: { slot: string }) {
  const [slots, setSlots] = useState<BannerSlot[]>([])
  useEffect(() => {
    api.banners().then((r) => setSlots(r.banners.filter((b) => b.slot === slot))).catch(() => {})
  }, [slot])
  if (slots.length === 0) return null
  return (
    <>
      {slots.map((b) => (
        <div className="card banner-slot" key={b.slot} data-testid={`banner-${b.slot}`}>
          <p className="sub" style={{ marginBottom: 4 }}>
            <span className="badge">{b.label}</span> · {b.provider}
          </p>
          <h3 style={{ marginTop: 0 }}>{b.headline}</h3>
          <p className="sub">{b.body}</p>
        </div>
      ))}
    </>
  )
}
