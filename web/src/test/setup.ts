import '@testing-library/jest-dom/vitest'

// jsdom has no layout, but menus watch their button for movement.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
}

window.scrollTo = () => {}
