import React from 'react';
import { Routes, Route } from 'react-router-dom';
import Setup from './pages/Setup';
import Room from './pages/Room';
import Coding from './pages/Coding';
import { Empty } from '@careerlab/ui-web';
export default function App() { return <Routes><Route path="/interviews" element={<Setup />}/><Route path="/interviews/:id" element={<Room />}/><Route path="/interviews/:id/code" element={<Coding />}/><Route path="*" element={<Empty title="面试入口不可用">请从工作台创建一次新练习。</Empty>}/></Routes>; }
