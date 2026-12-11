import { expect, test } from 'vitest';
import { overlay, underlay, type RidesOverGraph } from './ridesOver';

const graph: RidesOverGraph = {
  nodes: [
    { id: 'a', ridesOver: [] },
    { id: 'b', ridesOver: [] },
    { id: 'c', ridesOver: [] },
    { id: 'ip', ridesOver: ['if'] },
    { id: 'if', ridesOver: [] },
  ],
  links: [
    { id: 'tunnel', a: 'a', b: 'b', ridesOver: ['vlan'] },
    { id: 'vlan', a: 'a', b: 'b', ridesOver: ['cable1', 'cable2'] },
    { id: 'cable1', a: 'a', b: 'c', ridesOver: [] },
    { id: 'cable2', a: 'c', b: 'b', ridesOver: [] },
    { id: 'other', a: 'b', b: 'c', ridesOver: [] },
  ],
};

const sorted = (s: Set<string>) => [...s].sort();

test('underlay follows rides-over transitively and adds link ends', () => {
  expect(sorted(underlay(graph, 'tunnel'))).toEqual(['a', 'b', 'c', 'cable1', 'cable2', 'tunnel', 'vlan']);
});

test('underlay of a node holds the nodes it rides over', () => {
  expect(sorted(underlay(graph, 'ip'))).toEqual(['if', 'ip']);
});

test('underlay of an element that rides over nothing is the element and its ends', () => {
  expect(sorted(underlay(graph, 'other'))).toEqual(['b', 'c', 'other']);
  expect(sorted(underlay(graph, 'a'))).toEqual(['a']);
});

test('underlay terminates on cycles', () => {
  const cyclic: RidesOverGraph = {
    nodes: [
      { id: 'x', ridesOver: ['y'] },
      { id: 'y', ridesOver: ['z'] },
      { id: 'z', ridesOver: ['x'] },
      { id: 'self', ridesOver: ['self'] },
    ],
    links: [],
  };
  expect(sorted(underlay(cyclic, 'x'))).toEqual(['x', 'y', 'z']);
  expect(sorted(underlay(cyclic, 'self'))).toEqual(['self']);
});

test('underlay ignores IDs missing from the graph', () => {
  expect(sorted(underlay({ nodes: [{ id: 'n', ridesOver: ['gone'] }], links: [] }, 'n'))).toEqual(['gone', 'n']);
  expect(sorted(underlay(graph, 'unknown'))).toEqual(['unknown']);
});

test('overlay follows rides-over backwards and adds link ends', () => {
  expect(sorted(overlay(graph, 'cable1'))).toEqual(['a', 'b', 'c', 'cable1', 'tunnel', 'vlan']);
  expect(sorted(overlay(graph, 'if'))).toEqual(['if', 'ip']);
  expect(sorted(overlay(graph, 'other'))).toEqual(['b', 'c', 'other']);
  expect(sorted(overlay(graph, 'unknown'))).toEqual(['unknown']);
});

test('overlay terminates on cycles', () => {
  const cyclic: RidesOverGraph = {
    nodes: [
      { id: 'x', ridesOver: ['y'] },
      { id: 'y', ridesOver: ['x'] },
    ],
    links: [],
  };
  expect(sorted(overlay(cyclic, 'x'))).toEqual(['x', 'y']);
});
