try { document.documentElement.classList.toggle('dark', localStorage.getItem('memento.theme') === 'dark'); } catch {}
