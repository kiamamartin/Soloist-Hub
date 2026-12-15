class Toasts {
  list = $state<{ id: number; text: string; bad: boolean }[]>([]);
  #next = 0;

  show(text: string, bad = false) {
    if (this.list.some((t) => t.text === text)) return;
    const id = this.#next++;
    this.list.push({ id, text, bad });
    setTimeout(() => {
      this.list = this.list.filter((t) => t.id !== id);
    }, 5000);
  }
}

export const toasts = new Toasts();
