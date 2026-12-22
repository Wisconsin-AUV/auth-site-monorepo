const SIZE = 128
const MAX_LENGTH = 64 * 1024

// Shrinks an image to a 128x128 data: URL small enough for the API, keeping
// its shape and leaving the rest transparent.
export async function iconDataUrl(file: File): Promise<string> {
  const image = await createImageBitmap(file).catch(() => {
    throw new Error('That file isn’t an image this browser can read')
  })
  const canvas = document.createElement('canvas')
  canvas.width = SIZE
  canvas.height = SIZE
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('This browser can’t resize images')
  const scale = SIZE / Math.max(image.width, image.height)
  const width = image.width * scale
  const height = image.height * scale
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(image, (SIZE - width) / 2, (SIZE - height) / 2, width, height)
  image.close()

  // PNG keeps logos sharp, but a photo can be too big as one.
  for (const url of [
    canvas.toDataURL('image/png'),
    canvas.toDataURL('image/webp', 0.9),
    canvas.toDataURL('image/webp', 0.6),
  ]) {
    if (url.length < MAX_LENGTH) return url
  }
  throw new Error('That image has too much detail for an icon. Try a simpler one')
}
