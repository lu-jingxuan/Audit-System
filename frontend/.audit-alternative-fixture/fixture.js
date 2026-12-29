import { createApp } from 'vue'
import ConfirmationAlternatives from '../src/features/projects/ConfirmationAlternatives.vue'
import '../src/app/styles.css'
import '../src/components/workbench.css'
createApp(ConfirmationAlternatives, { projectId: 1 }).mount('#app')
