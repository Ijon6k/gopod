import { describe, expect, it } from 'bun:test';
import type { TopologyNode } from '../types';
import { buildAbsPositions, computeSmoothStepPath, distToPolyline, type Point } from './geometry';

describe('buildAbsPositions', () => {
	const nodes: TopologyNode[] = [
		{
			id: 'grp',
			type: 'group',
			isGroup: true,
			title: 'G',
			subtitle: '',
			x: 100,
			y: 50,
			width: 300,
			height: 200
		},
		{
			id: 'c1',
			type: 'container',
			parentId: 'grp',
			title: 'C1',
			subtitle: '',
			x: 20,
			y: 40,
			width: 120,
			height: 60
		},
		{ id: 'solo', type: 'domain', title: 'D', subtitle: '', x: 10, y: 20, width: 120, height: 50 }
	];

	it('moves child nodes along when parent group has a drag override', () => {
		const overrides = new Map<string, Point>([['grp', { x: 50, y: -10 }]]);
		const abs = buildAbsPositions(nodes, overrides);
		expect(abs.get('grp')).toEqual({ x: 150, y: 40 });
		expect(abs.get('c1')).toEqual({ x: 170, y: 80 });
		expect(abs.get('solo')).toEqual({ x: 10, y: 20 });
	});

	it('applies individual child drag override without shifting parent', () => {
		const overrides = new Map<string, Point>([['c1', { x: 15, y: 25 }]]);
		const abs = buildAbsPositions(nodes, overrides);
		expect(abs.get('grp')).toEqual({ x: 100, y: 50 });
		expect(abs.get('c1')).toEqual({ x: 135, y: 115 });
	});
});

describe('computeSmoothStepPath', () => {
	const src: TopologyNode = {
		id: 'a',
		type: 'domain',
		title: 'A',
		subtitle: '',
		x: 0,
		y: 0,
		width: 100,
		height: 40
	};
	const tgt: TopologyNode = {
		id: 'b',
		type: 'container',
		title: 'B',
		subtitle: '',
		x: 260,
		y: 120,
		width: 100,
		height: 40
	};
	const map = new Map<string, TopologyNode>([
		['a', src],
		['b', tgt]
	]);
	const abs = new Map<string, Point>([
		['a', { x: 0, y: 0 }],
		['b', { x: 260, y: 120 }]
	]);

	it('builds right-angle orthogonal 4-point path left-to-right', () => {
		const res = computeSmoothStepPath({ id: 'e1', sourceId: 'a', targetId: 'b' }, map, abs)!;
		expect(res.points.length).toBe(4);
		expect(res.points[0]).toEqual({ x: 100, y: 20 });
		expect(res.points[1]).toEqual({ x: 180, y: 20 });
		expect(res.points[2]).toEqual({ x: 180, y: 140 });
		expect(res.points[3]).toEqual({ x: 260, y: 140 });
		expect(res.endAngle).toBe(0);
	});

	it('detours around when target is left of source', () => {
		const backAbs = new Map<string, Point>([
			['a', { x: 300, y: 0 }],
			['b', { x: 0, y: 120 }]
		]);
		const res = computeSmoothStepPath({ id: 'e2', sourceId: 'a', targetId: 'b' }, map, backAbs)!;
		expect(res.points.length).toBe(6);
	});

	it('routes localhost vertically and wan-bottom as an L-step', () => {
		const loc = computeSmoothStepPath(
			{ id: 'e3', sourceId: 'a', targetId: 'b', kind: 'localhost' },
			map,
			abs
		)!;
		expect(loc.points.length).toBe(4);
		expect(loc.points[0].x).toBe(50);

		const wan = computeSmoothStepPath(
			{ id: 'e4', sourceId: 'a', targetId: 'b', sourceHandle: 'wan-bottom' },
			map,
			abs
		)!;
		expect(wan.points.length).toBe(3);
	});
});

describe('distToPolyline', () => {
	it('computes exact distance to orthogonal segment', () => {
		const pts: Point[] = [
			{ x: 0, y: 0 },
			{ x: 100, y: 0 },
			{ x: 100, y: 100 }
		];
		expect(distToPolyline(50, 6, pts)).toBe(6);
		expect(distToPolyline(104, 50, pts)).toBe(4);
	});
});
