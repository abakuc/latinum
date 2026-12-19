// One broker per document. The application supplies identity and action policy.
window.AbakucUI = (() => {
  const hosts = new Map()
  let serial = 0
  function islands(module, context, dispatch) {
    const broker = window.GoHTMXElmBroker
    const name = 'Abakuc' + ++serial
    window.Elm[name] = {
      init({ node }) {
        const record = hosts.get(node)
        if (!record?.flags || record.module !== module) throw Error('Unknown island')
        const child = document.createElement('div')
        node.replaceChildren(child)
        record.app = module.init({ node: child, flags: record.flags })
        delete record.flags
        return record.app
      },
    }
    function unmountWithin(root) {
      for (const [node, record] of hosts) {
        if (!root.contains(node)) continue
        record.app.ports.command.unsubscribe(record.command)
        broker.unmount(node)
        hosts.delete(node)
      }
    }
    function mount(node, flags) {
      if (hosts.has(node)) throw Error('Already mounted')
      const scope = context()
      const record = {
        module, flags,
        command(value) {
          if (scope === context() && node.isConnected && hosts.get(node) === record)
            dispatch(value)
        },
      }
      node.classList.add('elm-island')
      node.dataset.elmModule = name
      node.dataset.islandId = 'view-' + ++serial
      hosts.set(node, record)
      broker.mount(node)
      if (!record.app) {
        hosts.delete(node)
        throw Error('View unavailable')
      }
      record.app.ports.command.subscribe(record.command)
      return record.app
    }
    return { mount, unmountWithin }
  }
  function drawer(dialog, expand, full, close, dismiss) {
    function sync() {
      const wide = dialog.classList.contains('expanded')
      expand.title = wide ? 'Collapse' : 'Expand'
      expand.setAttribute('aria-label', expand.title + ' drawer')
      expand.textContent = wide ? '⤡' : '⤢'
      full.setAttribute('aria-pressed', String(dialog.classList.contains('full')))
    }
    expand.onclick = () => {
      dialog.classList.remove('full')
      dialog.classList.toggle('expanded')
      sync()
    }
    full.onclick = () => {
      dialog.classList.toggle('full')
      sync()
    }
    close.onclick = dismiss
    dialog.oncancel = e => {
      e.preventDefault()
      dismiss()
    }
    sync()
    return sync
  }
  // Issue a new ticket on every render, including when a tab is reselected.
  const requests = new WeakMap()
  function ticket(node, context) {
    const scope = context()
    const current = () => node.isConnected && requests.get(node) === current && context() === scope
    requests.set(node, current)
    return current
  }
  // Format conversion only. The host supplies precision and enforces limits.
  function digits(value, scale) {
    if (!Number.isInteger(scale) || scale < 0 || scale > 38 ||
        typeof value !== 'string' || value.length > 78 ||
        !/^(0|[1-9][0-9]*)(\.[0-9]+)?$/.test(value)) return null
    const [whole, fraction = ''] = value.split('.')
    if (fraction.length > scale) return null
    return (whole + fraction.padEnd(scale, '0')).replace(/^0+(?=.)/, '')
  }
  function filterOptions(select, query) {
    const key = query.trim().toLowerCase()
    const matches = []
    for (const option of select.options) {
      option.hidden = ![option.value, option.label].some(s => s.toLowerCase().includes(key))
      if (!option.hidden && !option.disabled) matches.push(option)
    }
    if (!matches.includes(select.selectedOptions[0])) select.selectedIndex = -1
    if (matches.length === 1) select.selectedIndex = matches[0].index
  }
  function canConfirm(reviewed, unchanged, valid) {
    return reviewed === true && unchanged === true && valid === true
  }
  return { islands, drawer, ticket, digits, filterOptions, canConfirm }
})()
