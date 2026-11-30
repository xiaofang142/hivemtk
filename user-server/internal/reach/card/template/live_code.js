// 活码落地页同源静态脚本。全局 CSP 为 script-src 'self'，因此页面不得内联 JS；
// 目标 URL 由页面 body 的 data-* 属性传入，本文件不含任何模板插值。
(function () {
    'use strict';

    // 检测是否为移动设备
    function isMobileDevice() {
        return /Android|webOS|iPhone|iPad|iPod|BlackBerry|IEMobile|Opera Mini/i.test(navigator.userAgent);
    }

    // 检测是否为微信浏览器
    function isWeChatBrowser() {
        return /MicroMessenger/i.test(navigator.userAgent);
    }

    // 记录点击统计（失败只记日志，不阻断跳转）
    function recordClick(clickURL) {
        if (!clickURL) {
            return;
        }
        fetch(clickURL, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({
                user_agent: navigator.userAgent,
                referrer: document.referrer
            })
        }).catch(function (error) {
            console.error('记录点击统计失败:', error);
        });
    }

    // 页面加载完成后执行
    document.addEventListener('DOMContentLoaded', function () {
        var body = document.body;
        var clickURL = body.getAttribute('data-click-url') || '';
        var entryURL = body.getAttribute('data-entry-url') || '';
        var landingURL = body.getAttribute('data-landing-url') || '';

        var desktopWarning = document.getElementById('desktop-warning');
        var mobileContent = document.getElementById('mobile-content');
        var redirectButton = document.getElementById('redirect-button');

        if (!isMobileDevice()) {
            // 非移动设备，显示警告信息
            desktopWarning.style.display = 'block';
            mobileContent.style.display = 'none';
            return;
        }

        // 移动设备，显示内容并设置跳转按钮
        desktopWarning.style.display = 'none';
        mobileContent.style.display = 'block';

        redirectButton.addEventListener('click', function () {
            recordClick(clickURL);

            // 根据是否为微信浏览器选择不同的跳转 URL；空 URL 不跳转。
            var redirectURL = isWeChatBrowser() ? entryURL : landingURL;
            if (redirectURL) {
                window.location.href = redirectURL;
            }
        });
    });
})();
