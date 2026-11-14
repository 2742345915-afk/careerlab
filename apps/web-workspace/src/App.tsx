import React from 'react';
import { Routes, Route } from 'react-router-dom';
import Dashboard from './pages/Dashboard';
import Resumes from './pages/Resumes';
import Jobs from './pages/Jobs';
import History from './pages/History';
import Preferences from './pages/Preferences';
import Practice from './pages/Practice';
import MemorySettings from './pages/MemorySettings';
import { Empty, PageHeader, Panel } from '@careerlab/ui-web';
export default function App() { return <Routes><Route path="/" element={<Dashboard />}/><Route path="/resumes" element={<Resumes />}/><Route path="/jobs" element={<Jobs />}/><Route path="/history" element={<History />}/><Route path="/settings" element={<Preferences />}/><Route path="/settings/memory" element={<MemorySettings />}/><Route path="/practice" element={<Practice />}/><Route path="*" element={<Empty title="没有找到这个页面">请使用左侧导航返回工作台。</Empty>}/></Routes>; }
