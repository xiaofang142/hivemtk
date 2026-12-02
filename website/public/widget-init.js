window.MarketingChatWidgetConfig = {
  identifyCode: 'cid_otRQLSPKjC-IfcUSn9UgEpV1',
  apiBaseURL: 'https://work.xapptool.cn',
  title: 'HiveMTK 在线客服',
  welcome: '您好！我是 HiveMTK 智能客服，请问有什么可以帮您？',
  color: '#1989fa',
  position: 'bottom-right',
  events: {
    onOpen: function () {
      var widgetButton = document.querySelector('.mcw-floating-btn');
      if (widgetButton) widgetButton.setAttribute('aria-expanded', 'true');
    },
    onClose: function () {
      var widgetButton = document.querySelector('.mcw-floating-btn');
      if (widgetButton) widgetButton.setAttribute('aria-expanded', 'false');
    }
  }
};
(function () {
  var widgetScript = document.createElement('script');
  widgetScript.src = 'https://work.xapptool.cn/embed/marketing-chat-widget.iife.js';
  widgetScript.async = true;
  widgetScript.onerror = function () {
    console.error('[客服浮标] SDK 加载失败：work.xapptool.cn/embed/marketing-chat-widget.iife.js');
  };
  document.head.appendChild(widgetScript);
})();
