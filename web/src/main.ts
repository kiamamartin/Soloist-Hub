import "@fontsource/figtree";
import "@fontsource/jetbrains-mono";
import { mount } from "svelte";
import App from "./App.svelte";
import "./lib/tokens.css";

const target = document.getElementById("app");
if (!target) throw new Error("#app element missing");

mount(App, { target });
