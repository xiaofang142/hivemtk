export function widgetScript(channel, identifyCode) {
  if (!channel) return ''
  const script = document.createElement('script')
  script.src = `${window.location.origin}/embed/marketing-chat-widget.iife.js`
  script.dataset.apiBaseUrl = window.location.origin
  script.dataset.identifyCode = identifyCode || 'YOUR_CHANNEL_IDENTIFY_CODE'
  script.dataset.position = channel.widget_position || 'bottom-right'
  script.dataset.color = channel.widget_color || '#1989fa'
  if (channel.widget_title) script.dataset.title = channel.widget_title
  if (channel.welcome_message) script.dataset.welcome = channel.welcome_message
  return script.outerHTML
}
