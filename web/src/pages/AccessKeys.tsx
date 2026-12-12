import { Text } from '@mantine/core';
import { PageHeader } from '../components/common';
import { AccessKeysTable } from '../components/AccessKeysTable';

export default function AccessKeys() {
  return (
    <>
      <PageHeader title="Access keys" />
      <Text c="dimmed" size="sm" mb="md">
        Access keys (service accounts) let applications act on behalf of a user. Each key inherits the user's permissions, unless you restrict it with its own policy.
      </Text>
      <AccessKeysTable showSearch />
    </>
  );
}
