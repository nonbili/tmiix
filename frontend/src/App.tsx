import { isMobile } from './lib/platform'
import { AppAutoLock } from './components/app/AppAutoLock'
import { AppBootstrap } from './components/app/AppBootstrap'
import { AppFileDrop } from './components/app/AppFileDrop'
import { AppHotkeys } from './components/app/AppHotkeys'
import { AppPersistence } from './components/app/AppPersistence'
import { AboutDialog } from './components/dialog/AboutDialog'
import { AskpassDialog } from './components/dialog/AskpassDialog'
import { SSHKnownHosts } from './components/dialog/SSHKnownHosts'
import { SSHKeyManager } from './components/dialog/SSHKeyManager'
import { SSHServerEditor } from './components/dialog/SSHServerEditor'
import { PortForwardsDialog } from './components/dialog/PortForwardsDialog'
import { SSHHostTrustDialog } from './components/dialog/SSHHostTrustDialog'
import { ConfirmDialog } from './components/dialog/ConfirmDialog'
import { KeyRowDialog } from './components/dialog/KeyRowDialog'
import { ShortcutsDialog } from './components/dialog/ShortcutsDialog'
import { CommandPalette } from './components/palette/CommandPalette'
import { SessionPalette } from './components/palette/SessionPalette'
import { RunbookDialog } from './components/sidebar/RunbookDialog'
import { Sidebar } from './components/sidebar/Sidebar'
import { TerminalWorkspace } from './components/terminal/TerminalWorkspace'
import { Toaster } from './components/toast/Toaster'
import { TopBar } from './components/topbar/TopBar'

function App() {
  return (
    <div className="grid grid-rows-[auto_1fr] h-screen bg-background text-foreground antialiased app-shell">
      <AppBootstrap />
      <AppPersistence />
      <AppFileDrop />
      <AppHotkeys />
      <TopBar />

      <div className={'relative grid grid-cols-[auto_1fr] min-h-0 overflow-hidden' + (isMobile() ? ' android-workspace' : '')}>
        <Sidebar />
        <TerminalWorkspace />
      </div>

      <SessionPalette />
      <CommandPalette />
      <SSHKeyManager />
      <SSHKnownHosts />
      <SSHServerEditor />
      <PortForwardsDialog />
      <SSHHostTrustDialog />
      <AskpassDialog />
      <ConfirmDialog />
      <AboutDialog />
      {isMobile() ? <KeyRowDialog /> : <ShortcutsDialog />}
      <RunbookDialog />
      <Toaster />
      {isMobile() && <AppAutoLock />}
    </div>
  )
}

export default App
