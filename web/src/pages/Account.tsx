import { useState } from 'react';
import { Alert, Button, Paper, PasswordInput, Stack, Text, Title } from '@mantine/core';
import { api } from '../api';
import { useApp } from '../auth';
import { PageHeader } from '../components/common';
import SecuritySettings from '../components/Security';
import { notifyErr, notifyOk } from '../util';

export default function Account() {
  const { app, refreshMe } = useApp();
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const mismatch = confirm !== '' && next !== confirm;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (next !== confirm) return;
    setBusy(true);
    try {
      await api.put('/api/app/me/password', { current, new: next });
      notifyOk('Password changed. Other browsers have been logged out.');
      setCurrent('');
      setNext('');
      setConfirm('');
    } catch (err) {
      notifyErr(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Account" />
      <Paper withBorder p="lg" maw={480}>
        <form onSubmit={submit}>
          <Stack>
            <Text>
              Signed in as <b>{app.username}</b>
              {app.isAdmin ? ' (app administrator)' : ''}.
            </Text>
            <PasswordInput label="Current password" value={current} onChange={(e) => setCurrent(e.currentTarget.value)} required autoComplete="current-password" />
            <PasswordInput label="New password" description="At least 10 characters." value={next} onChange={(e) => setNext(e.currentTarget.value)} required autoComplete="new-password" />
            <PasswordInput
              label="Confirm new password"
              value={confirm}
              onChange={(e) => setConfirm(e.currentTarget.value)}
              error={mismatch ? 'Does not match' : undefined}
              required
              autoComplete="new-password"
            />
            <Alert variant="light" color="blue">
              Your saved server credentials stay readable: they are re-encrypted with the new password.
            </Alert>
            <Button type="submit" loading={busy} disabled={mismatch} w="fit-content">
              Change password
            </Button>
          </Stack>
        </form>
      </Paper>
      <Title order={3} mt="xl" mb="md">
        Sign-in security
      </Title>
      <Paper withBorder p="lg" maw={720}>
        <SecuritySettings onChange={refreshMe} />
      </Paper>
    </>
  );
}
