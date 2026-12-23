import '@testing-library/jest-dom/vitest'

// jsdom has no layout, but menus watch their button for movement.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
}

window.scrollTo = () => {}

// Nor does it have media queries. This is a light device without any other settings.
window.matchMedia ??= (media) =>
  Object.assign(new EventTarget(), {
    media,
    matches: false,
    onchange: null,
    addListener() {},
    removeListener() {},
  })
