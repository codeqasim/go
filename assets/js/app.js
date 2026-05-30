(() => {
  const state = {
    initialVersion: null,
    started: false,
  };

  // Exposed for quick debugging from DevTools when needed.
  window.__goPanelDevState = state;

  async function checkVersion() {
    try {
      const response = await fetch('/__version', { cache: 'no-store' });
      if (!response.ok) {
        return;
      }

      const version = (await response.text()).trim();
      if (!version) {
        return;
      }

      if (state.initialVersion === null) {
        state.initialVersion = version;
        return;
      }

      if (version !== state.initialVersion) {
        window.location.reload();
      }
    } catch (_) {
      // Ignore transient network errors while the server is restarting.
    }
  }

  function initSwup() {
    if (!window.Swup) {
      return;
    }

    // Keep one Swup instance for the session.
    if (!window.__goPanelSwup) {
      try {
        window.__goPanelSwup = new window.Swup({
          containers: ['#swup'],
        });
      } catch (_) {
        // Keep live-reload running even if Swup fails to initialize.
      }
    }
  }

  function startDevRuntime() {
    if (state.started) {
      return;
    }

    state.started = true;
    checkVersion();
    setInterval(checkVersion, 1000);
    initSwup();
    initButtonLoading();
  }

  function markButtonLoading(button) {
    if (!button || button.dataset.loading === '1' || button.disabled) {
      return;
    }

    button.dataset.loading = '1';
    button.disabled = true;
    button.classList.add('btn-loading');

    if (button.tagName === 'INPUT') {
      button.dataset.originalValue = button.value;
      button.value = 'Loading...';
      return;
    }

    const iconText = Array.from(button.querySelectorAll('.material-icons, .material-icons-outlined'))
      .map((node) => node.textContent || '')
      .join(' ')
      .trim();
    let label = button.textContent.trim() || 'Loading';
    if (iconText) {
      label = label.replace(iconText, '').trim() || 'Loading';
    }
    button.dataset.originalHtml = button.innerHTML;
    button.innerHTML = '<span class="btn-loading-content"><span class="btn-loading-spinner" aria-hidden="true"></span><span>' + label + '...</span></span>';
  }

  function initButtonLoading() {
    document.addEventListener('click', (event) => {
      const button = event.target.closest('button, input[type="submit"], input[type="button"]');
      if (!button || button.dataset.noLoading === '1') {
        return;
      }

      // For form submit controls, apply loading in the submit handler to avoid blocking submit.
      const isSubmitControl =
        (button.tagName === 'BUTTON' && (button.type === 'submit' || button.type === '')) ||
        (button.tagName === 'INPUT' && button.type === 'submit');
      if (isSubmitControl && button.form) {
        return;
      }

      markButtonLoading(button);
    });

    document.addEventListener('submit', (event) => {
      const form = event.target;
      if (!(form instanceof HTMLFormElement)) {
        return;
      }

      const submitButton = form.querySelector('button[type="submit"], button:not([type]), input[type="submit"]');
      if (submitButton && submitButton.dataset.noLoading !== '1') {
        markButtonLoading(submitButton);
      }
    });
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', startDevRuntime, { once: true });
  } else {
    startDevRuntime();
  }

  window.addEventListener('pageshow', () => {
    checkVersion();
  });
})();
