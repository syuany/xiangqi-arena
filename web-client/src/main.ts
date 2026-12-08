import { createApp } from 'vue';
import './styles/fonts.css';
import { preloadWebFonts } from './game/assetPreloader';
import App from './App.vue';

// Eagerly trigger subsetted WOFF2 WebFont downloads on initial site entry
// (~30 KB total, content-hashed immutable) to eliminate first-paint FOUT.
void preloadWebFonts();

createApp(App).mount('#app');
