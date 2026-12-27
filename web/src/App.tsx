import AppLayout from '@/components/AppLayout';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import LoginPage from '@/pages/Login';
import SettingsPage from '@/pages/Settings';
import TargetsPage from '@/pages/Targets';
import TaskQueuePage from '@/pages/TaskQueue';
import TelegramPage from '@/pages/Telegram';
import { api } from '@/services/api';
import { useEffect, useState } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';

type AuthState = 'loading' | 'authenticated' | 'unauthenticated';

export default function App() {
  const [authState, setAuthState] = useState<AuthState>('loading');

  useEffect(() => {
    let cancelled = false;
    api
      .getAuthStatus()
      .then((status) => {
        if (!cancelled) {
          setAuthState(status.authenticated ? 'authenticated' : 'unauthenticated');
        }
      })
      .catch(() => {
        if (!cancelled) {
          setAuthState('unauthenticated');
        }
      });
    const handleUnauthorized = () => setAuthState('unauthenticated');
    window.addEventListener('recgram-unauthorized', handleUnauthorized);
    return () => {
      cancelled = true;
      window.removeEventListener('recgram-unauthorized', handleUnauthorized);
    };
  }, []);

  if (authState === 'loading') {
    return null;
  }
  if (authState === 'unauthenticated') {
    return (
      <>
        <LoginPage onLogin={() => setAuthState('authenticated')} />
        <Toaster />
      </>
    );
  }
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
