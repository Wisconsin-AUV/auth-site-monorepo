import BoringAvatar from 'boring-avatars'
import React, { memo } from 'react'

const COLORS = ['#0c4a6e', '#0284c7', '#38bdf8', '#bae6fd', '#f59e0b']

interface AvatarProps {
  seed: string
  className?: string
  style?: React.CSSProperties
}

export const Avatar = memo(({ seed, className, style }: AvatarProps) => (
  // Always beside a name or inside a labelled button, so it has nothing to add.
  <span
    aria-hidden
    data-slot="avatar"
    className={`inline-flex overflow-hidden rounded-full ${className ?? ''}`}
    style={style}
  >
    <BoringAvatar name={seed} variant="beam" colors={COLORS} size="100%" />
  </span>
))
