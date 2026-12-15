import DOMPurify from 'dompurify'

export function subjectTooLong(subject) {
  return Array.from(subject.trim()).length > 255
}

export function composeDraftContent(original, edited) {
  if (edited === original) return original
  const body = DOMPurify.sanitize(edited, { USE_PROFILES: { html: true } })
  if (!original) return body
  const email = new DOMParser().parseFromString(original, 'text/html')
  if (!email.doctype && !email.head.childElementCount && !/^\s*<(?:html|body|head)\b/i.test(original)) return body
  email.body.innerHTML = body
  const doctype = email.doctype ? new XMLSerializer().serializeToString(email.doctype) + '\n' : ''
  return doctype + email.documentElement.outerHTML
}
