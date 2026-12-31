import React from "react";
import ReactDOM from "react-dom/client";
import "./styles.css";
import { App } from "./App";
import { FlyoutView } from "./components/FlyoutView";

const params = new URLSearchParams(window.location.search);
const isFlyout = params.get("mode") === "flyout";

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>{isFlyout ? <FlyoutView /> : <App />}</React.StrictMode>
);
