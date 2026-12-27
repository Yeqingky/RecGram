import AppLayout from '@/components/AppLayout';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import SettingsPage from '@/pages/Settings';
import TargetsPage from '@/pages/Targets';
import TaskQueuePage from '@/pages/TaskQueue';
import TelegramPage from '@/pages/Telegram';
import { Navigate, Route, Routes } from 'react-router-dom';

export default function App() {
  return (
    <TooltipProvider>
      <Routes>
        <Route element={<AppLayout />}>
          <Route index element={<Navigate to="/targets" replace />} />
          <Route path="targets" element={<TargetsPage />} />
          <Route path="tasks" element={<TaskQueuePage />} />
          <Route path="telegram" element={<TelegramPage />} />
          <Route path="settings" element={<SettingsPage />} />
          <Route path="*" element={<Navigate to="/targets" replace />} />
        </Route>
      </Routes>
      <Toaster />
    </TooltipProvider>
  );
}
